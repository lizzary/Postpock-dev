// Package access 管理网页访问权限和程序级访问设置。
package access

import (
	"context"
	"errors"
	"sync"
	"time"

	"postpock/internal/config"
)

var (
	ErrUnauthorized   = errors.New("invalid password or session")
	ErrPasswordLength = errors.New("password must be 4 to 128 characters")
	ErrConflict       = errors.New("operation unavailable in the current access state")
)

type State struct {
	LoginRequired     bool    `json:"loginRequired"`
	FirstRun          bool    `json:"firstRun"`
	PasswordEnabled   bool    `json:"passwordEnabled"`
	PasswordChangedAt *string `json:"passwordChangedAt"`
	ServerEnabled     bool    `json:"serverEnabled"`
	ServerActive      bool    `json:"serverActive"`
	MCPEnabled        bool    `json:"mcpEnabled"`
}

type Service struct {
	store        *config.Store
	serverActive bool
	changed      func()

	// 串行执行密码计算，限制 Argon2 内存占用，不阻塞其他设备的普通请求。
	credentials sync.Mutex
	failures    map[string]failures

	mu         sync.Mutex
	primary    func(context.Context) (*Keys, func(), error)
	mcpEnabled bool
	sessions   map[string]*session
	anonymous  chan struct{} // 无密码时供所有匿名连接共用
	closed     bool
}

func New(store *config.Store, changed func()) (*Service, error) {
	c := store.Snapshot()
	s := &Service{
		store:        store,
		serverActive: c.Server.LAN,
		changed:      changed,
		failures:     make(map[string]failures),
		sessions:     make(map[string]*session),
	}
	if hash := c.Security.PasswordHash; hash == "" {
		s.anonymous = make(chan struct{})
	} else if _, _, err := parseHash(hash); err != nil {
		return nil, store.FieldError("security.password_hash", err)
	}
	return s, nil
}

// Close 结束所有连接并停止计时器，不等待尚在进行的密码计算。
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.anonymous != nil {
		close(s.anonymous)
	}
	for token := range s.sessions {
		s.revoke(token)
	}
}

func (s *Service) State(token string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.store.Snapshot()
	state := State{
		LoginRequired:   s.anonymous == nil && s.lookup(token) == nil,
		FirstRun:        !c.Setup.Done,
		PasswordEnabled: s.anonymous == nil,
		ServerEnabled:   c.Server.LAN,
		ServerActive:    s.serverActive,
		MCPEnabled:      c.MCP.Enabled,
	}
	if s.primary != nil {
		state.MCPEnabled = s.mcpEnabled
	}
	if state.PasswordEnabled && c.Security.PasswordChangedAt != "" {
		state.PasswordChangedAt = &c.Security.PasswordChangedAt
	}
	return state
}

func (s *Service) Login(token, ip, password string) (string, error) {
	s.credentials.Lock()
	defer s.credentials.Unlock()
	hash := s.store.Snapshot().Security.PasswordHash
	if hash == "" {
		return "", ErrConflict
	}
	if err := s.verify(ip, password, hash); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", ErrConflict
	}
	s.revoke(token)
	return s.issue(), nil
}

func (s *Service) SetPassword(token, ip, current, password string) (string, error) {
	s.credentials.Lock()
	defer s.credentials.Unlock()
	if old := s.store.Snapshot().Security.PasswordHash; old != "" {
		if s.State(token).LoginRequired {
			return "", ErrUnauthorized
		}
		if err := s.verify(ip, current, old); err != nil {
			return "", err
		}
	} else if password == "" {
		return "", ErrConflict
	}
	hash, err := hashPassword(password)
	if err != nil {
		return "", err
	}
	return s.save(&token, hash, nil)
}

func (s *Service) ResetPassword() error {
	s.credentials.Lock()
	defer s.credentials.Unlock()
	_, err := s.save(nil, "", nil)
	return err
}

type setup struct{ server, mcp bool }

func (s *Service) Setup(token, password string, server, mcp bool) (string, error) {
	s.credentials.Lock()
	defer s.credentials.Unlock()
	state := s.State(token)
	if state.LoginRequired {
		return "", ErrUnauthorized
	}
	if !state.FirstRun || (state.PasswordEnabled && password != "") {
		return "", ErrConflict
	}
	// 用户可能在完成引导前已启用密码。引导不能绕过当前密码验证去修改它。
	hash := s.store.Snapshot().Security.PasswordHash
	if password != "" {
		var err error
		hash, err = hashPassword(password)
		if err != nil {
			return "", err
		}
	}
	return s.save(&token, hash, &setup{server, mcp})
}

// 读取请求体或计算密码期间设备可能已锁定。持有 mu 复核会话并提交，
// 只有终端操作允许 token 为 nil。
func (s *Service) checkLocked(token *string) error {
	if s.closed {
		return ErrConflict
	}
	if token != nil && s.anonymous == nil && s.lookup(*token) == nil {
		return ErrUnauthorized
	}
	return nil
}

func (s *Service) updateLocked(token *string, edit func(*config.Config) error) error {
	if err := s.checkLocked(token); err != nil {
		return err
	}
	return s.store.Update(edit)
}

// save 在持有 credentials 时调用。保存失败不改变任何会话。
func (s *Service) save(token *string, hash string, first *setup) (string, error) {
	s.mu.Lock()
	var passwordChanged bool
	err := s.updateLocked(token, func(c *config.Config) error {
		if first != nil {
			c.Setup.Done = true
			c.Server.LAN = first.server
			if s.primary == nil {
				c.MCP.Enabled = first.mcp
			} else if err := s.setMCP(first.mcp); err != nil {
				return err
			}
		}
		passwordChanged = hash != c.Security.PasswordHash
		if passwordChanged {
			c.Security.PasswordHash = hash
			c.Security.PasswordChangedAt = ""
			if hash != "" {
				c.Security.PasswordChangedAt = time.Now().Format(time.RFC3339)
			}
		}
		return nil
	})
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	var keep string
	if hash != "" {
		if s.anonymous != nil {
			close(s.anonymous)
			s.anonymous = nil
			keep = s.issue()
		} else {
			keep = *token
		}
	} else if s.anonymous == nil {
		s.anonymous = make(chan struct{})
	}
	if passwordChanged {
		clear(s.failures)
		for id := range s.sessions {
			if id != keep {
				s.revoke(id)
			}
		}
	}
	s.mu.Unlock()
	s.changed()
	return keep, nil
}

func (s *Service) toggle(token *string, edit func(*config.Config) error) error {
	s.mu.Lock()
	err := s.updateLocked(token, edit)
	s.mu.Unlock()
	if err == nil {
		s.changed()
	}
	return err
}

func (s *Service) SetServer(token *string, enabled bool) error {
	return s.toggle(token, func(c *config.Config) error {
		c.Server.LAN = enabled
		return nil
	})
}

func (s *Service) SetMCP(token *string, enabled bool) error {
	s.mu.Lock()
	err := s.checkLocked(token)
	if err == nil {
		if s.primary != nil {
			err = s.setMCP(enabled)
		} else {
			err = s.store.Update(func(c *config.Config) error { c.MCP.Enabled = enabled; return nil })
		}
	}
	s.mu.Unlock()
	if err == nil {
		s.changed()
	}
	return err
}
