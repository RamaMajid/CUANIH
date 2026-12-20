package httpx

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RedisRateLimitStore implements distributed fixed-window rate limiting over RESP2
// using only the Go standard library so local builds stay lean and offline-capable.
type RedisRateLimitStore struct {
	addr     string
	useTLS   bool
	username string
	password string
	db       int
	prefix   string
	timeout  time.Duration
	now      func() time.Time
}

// NewRedisRateLimitStore parses redis:// or rediss:// URLs into a distributed RateLimitStore.
func NewRedisRateLimitStore(redisURL, prefix string) (*RedisRateLimitStore, error) {
	trimmed := strings.TrimSpace(redisURL)
	if trimmed == "" {
		return nil, errors.New("empty redis url")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid redis url: %w", err)
	}
	if parsed.Scheme != "redis" && parsed.Scheme != "rediss" {
		return nil, fmt.Errorf("unsupported redis scheme %q", parsed.Scheme)
	}
	host := parsed.Host
	if host == "" {
		return nil, errors.New("missing redis host")
	}
	if !strings.Contains(host, ":") {
		host += ":6379"
	}

	dbNum := 0
	if path := strings.TrimPrefix(parsed.Path, "/"); path != "" {
		n, convErr := strconv.Atoi(path)
		if convErr != nil || n < 0 {
			return nil, fmt.Errorf("invalid redis db index %q", path)
		}
		dbNum = n
	}

	var username, password string
	if parsed.User != nil {
		username = parsed.User.Username()
		password, _ = parsed.User.Password()
	}

	if strings.TrimSpace(prefix) == "" {
		prefix = "cuanih:rl"
	}

	return &RedisRateLimitStore{
		addr:     host,
		useTLS:   parsed.Scheme == "rediss",
		username: username,
		password: password,
		db:       dbNum,
		prefix:   strings.TrimRight(prefix, ":"),
		timeout:  250 * time.Millisecond,
		now:      func() time.Time { return time.Now().UTC() },
	}, nil
}

// Allow increments the per-window counter in Redis and sets expiry on the first hit.
func (s *RedisRateLimitStore) Allow(key string, limit int, window time.Duration) (bool, time.Duration, error) {
	if limit <= 0 {
		return true, 0, nil
	}
	if window <= 0 {
		window = time.Minute
	}

	conn, err := s.dial()
	if err != nil {
		return false, 0, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(s.timeout))
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))

	if s.password != "" {
		if s.username != "" {
			if _, err := sendRESP(rw, "AUTH", s.username, s.password); err != nil {
				return false, 0, err
			}
		} else {
			if _, err := sendRESP(rw, "AUTH", s.password); err != nil {
				return false, 0, err
			}
		}
	}
	if s.db > 0 {
		if _, err := sendRESP(rw, "SELECT", strconv.Itoa(s.db)); err != nil {
			return false, 0, err
		}
	}

	now := s.now()
	winSecs := int64(window.Seconds())
	if winSecs < 1 {
		winSecs = 1
	}
	bucket := now.Unix() / winSecs
	redisKey := fmt.Sprintf("%s:%s:%d", s.prefix, key, bucket)

	resp, err := sendRESP(rw, "INCR", redisKey)
	if err != nil {
		return false, 0, err
	}
	count, err := strconv.Atoi(resp)
	if err != nil {
		return false, 0, fmt.Errorf("unexpected redis INCR reply %q: %w", resp, err)
	}
	if count == 1 {
		_, _ = sendRESP(rw, "EXPIRE", redisKey, strconv.FormatInt(winSecs+1, 10))
	}

	if count > limit {
		windowEnd := time.Unix((bucket+1)*winSecs, 0).UTC()
		retryAfter := windowEnd.Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter, nil
	}
	return true, 0, nil
}

func (s *RedisRateLimitStore) dial() (net.Conn, error) {
	dialer := &net.Dialer{Timeout: s.timeout}
	if s.useTLS {
		return tls.DialWithDialer(dialer, "tcp", s.addr, &tls.Config{MinVersion: tls.VersionTLS12})
	}
	return dialer.Dial("tcp", s.addr)
}

func sendRESP(rw *bufio.ReadWriter, args ...string) (string, error) {
	var b strings.Builder
	b.WriteString("*")
	b.WriteString(strconv.Itoa(len(args)))
	b.WriteString("\r\n")
	for _, arg := range args {
		b.WriteString("$")
		b.WriteString(strconv.Itoa(len(arg)))
		b.WriteString("\r\n")
		b.WriteString(arg)
		b.WriteString("\r\n")
	}
	if _, err := rw.WriteString(b.String()); err != nil {
		return "", err
	}
	if err := rw.Flush(); err != nil {
		return "", err
	}

	line, err := rw.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if len(line) == 0 {
		return "", errors.New("empty redis response")
	}
	switch line[0] {
	case '+', ':':
		return line[1:], nil
	case '-':
		return "", errors.New(line[1:])
	default:
		return "", fmt.Errorf("unsupported redis reply prefix %q", line[0])
	}
}
