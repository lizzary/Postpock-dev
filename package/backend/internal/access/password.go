package access

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	memory      = 64 * 1024 // KiB
	iterations  = 3
	parallelism = 4
	saltSize    = 16
	keySize     = 32
)

// 只接受程序使用的参数，避免按配置文件中任意大小的值分配内存。
var hashPrefix = fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$", argon2.Version, memory, iterations, parallelism)

func validLength(password string) bool {
	n := utf8.RuneCountInString(password)
	return n >= 4 && n <= 128
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, keySize)
}

func hashPassword(password string) (string, error) {
	if password == "" {
		return "", nil
	}
	if !validLength(password) {
		return "", ErrPasswordLength
	}
	salt := make([]byte, saltSize)
	rand.Read(salt)
	return hashPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" +
		base64.RawStdEncoding.EncodeToString(derive(password, salt)), nil
}

func parseHash(hash string) (salt, key []byte, err error) {
	enc := base64.RawStdEncoding.Strict()
	body, ok := strings.CutPrefix(hash, hashPrefix)
	a, b, sep := strings.Cut(body, "$")
	if ok && sep && len(a) == enc.EncodedLen(saltSize) && len(b) == enc.EncodedLen(keySize) {
		salt, errSalt := enc.DecodeString(a)
		key, errKey := enc.DecodeString(b)
		if errSalt == nil && errKey == nil && len(salt) == saltSize && len(key) == keySize {
			return salt, key, nil
		}
	}
	return nil, nil, errors.New("invalid Argon2id password hash")
}

type failures struct {
	count int
	until time.Time
}

type RateLimitError struct {
	RetryAfter int
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("too many password attempts, retry in %d seconds", e.RetryAfter)
}

// 登录和验证当前密码共用按地址计数的限制。调用时持有 credentials。
func (s *Service) verify(ip, password, hash string) error {
	f := s.failures[ip]
	if !f.until.IsZero() {
		if left := time.Until(f.until); left > 0 {
			return &RateLimitError{RetryAfter: int((left + time.Second - 1) / time.Second)}
		}
		f = failures{}
	}
	salt, key, err := parseHash(hash)
	if err != nil {
		return err
	}
	if validLength(password) && subtle.ConstantTimeCompare(derive(password, salt), key) == 1 {
		delete(s.failures, ip)
		return nil
	}
	f.count++
	if f.count == 5 {
		f.until = time.Now().Add(30 * time.Second)
		s.failures[ip] = f
		return &RateLimitError{RetryAfter: 30}
	}
	s.failures[ip] = f
	return ErrUnauthorized
}
