package access

import (
	"crypto/rand"
	"time"
)

const idleLimit = 30 * 24 * time.Hour

type session struct {
	expires time.Time
	timer   *time.Timer
	done    chan struct{}
}

// Authorize 只在收到请求时刷新有效期。SSE 心跳和状态推送不应延长会话。
func (s *Service) Authorize(token string) (invalidated <-chan struct{}, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, false
	}
	if s.anonymous != nil {
		return s.anonymous, true
	}
	sess := s.lookup(token)
	if sess == nil {
		return nil, false
	}
	sess.expires = time.Now().Add(idleLimit)
	return sess.done, true
}

func (s *Service) Lock(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoke(token)
}

func (s *Service) lookup(token string) *session {
	sess := s.sessions[token]
	if sess != nil && !time.Now().Before(sess.expires) {
		s.revoke(token)
		return nil
	}
	return sess
}

func (s *Service) revoke(token string) {
	if sess := s.sessions[token]; sess != nil {
		sess.timer.Stop()
		close(sess.done)
		delete(s.sessions, token)
	}
}

func (s *Service) issue() string {
	token := rand.Text()
	sess := &session{expires: time.Now().Add(idleLimit), done: make(chan struct{})}
	s.sessions[token] = sess
	// 无需为每次访问重置定时器。到期再核对最近一次访问，连着 SSE 也能按时失效。
	sess.timer = time.AfterFunc(idleLimit, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if active := s.lookup(token); active != nil {
			active.timer.Reset(time.Until(active.expires))
		}
	})
	return token
}
