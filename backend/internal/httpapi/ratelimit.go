package httpapi

import (
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// rateLimiter implements a simple in-memory sliding window rate limiter.
type rateLimiter struct {
	mu       sync.Mutex
	requests map[string][]time.Time
	window   time.Duration
	max      int
}

// newRateLimiter creates a new rate limiter.
// window defines the sliding window duration, max is the maximum number of
// requests allowed within that window.
func newRateLimiter(window time.Duration, max int) *rateLimiter {
	return &rateLimiter{
		requests: make(map[string][]time.Time),
		window:   window,
		max:      max,
	}
}

// allow checks if the request from the given key is allowed.
// It returns true if the request is within the rate limit.
func (rl *rateLimiter) allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-rl.window)

	// Prune old requests
	times := rl.requests[key]
	idx := 0
	for idx < len(times) && times[idx].Before(windowStart) {
		idx++
	}
	if idx > 0 {
		times = times[idx:]
		rl.requests[key] = times
	}

	// Check limit
	if len(times) >= rl.max {
		return false
	}

	// Record this request
	rl.requests[key] = append(times, now)
	return true
}

// retryAfter returns the duration until the next request is allowed.
func (rl *rateLimiter) retryAfter(key string) time.Duration {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-rl.window)

	times := rl.requests[key]
	idx := 0
	for idx < len(times) && times[idx].Before(windowStart) {
		idx++
	}

	if idx >= len(times) || len(times) < rl.max {
		return 0
	}

	// The oldest request in the window determines when a slot opens
	oldest := times[idx]
	retry := oldest.Add(rl.window).Sub(now)
	if retry < 0 {
		retry = 0
	}
	if retry > rl.window {
		retry = rl.window
	}
	return retry
}

// authRateLimiters holds rate limiters for different auth endpoints.
var authRateLimiters = struct {
	login    *rateLimiter
	register *rateLimiter
	validate *rateLimiter
	recovery *rateLimiter
}{
	login:    newRateLimiter(1*time.Minute, 10),
	register: newRateLimiter(1*time.Minute, 5),
	validate: newRateLimiter(1*time.Minute, 10),
	recovery: newRateLimiter(1*time.Minute, 5),
}

// rateLimitMiddleware returns a middleware that enforces rate limits on auth
// endpoints based on the client IP.
func rateLimitMiddleware(limiter *rateLimiter, key string, trustedProxies []string) func(http.Handler) http.Handler {
	// Build a set of trusted CIDR ranges
	trusted := make([]*net.IPNet, 0, len(trustedProxies))
	for _, cidr := range trustedProxies {
		_, subnet, err := net.ParseCIDR(cidr)
		if err != nil {
			// Treat as a single IP
			ip := net.ParseIP(strings.TrimSpace(cidr))
			if ip != nil {
				bit := 32
				if ip.To4() == nil {
					bit = 128
				}
				subnet = &net.IPNet{IP: ip, Mask: net.CIDRMask(bit, bit)}
			}
		}
		if subnet != nil {
			trusted = append(trusted, subnet)
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r, trusted)
			if !limiter.allow(ip + ":" + key) {
				retryAfter := limiter.retryAfter(ip + ":" + key)
				seconds := int(math.Ceil(retryAfter.Seconds()))
				if seconds < 1 {
					seconds = 1
				}
				w.Header().Set("Retry-After", itoa(seconds))
				WriteError(w, RateLimited("too many requests, please try again later"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// itoa converts an integer to a string without allocating.
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	idx := len(buf)
	for i > 0 {
		idx--
		buf[idx] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[idx:])
}

// clientIP extracts the client IP from the request.
// If trustedProxies is non-empty, X-Forwarded-For and X-Real-IP are only
// trusted when the immediate connection comes from a trusted proxy.
func clientIP(r *http.Request, trustedProxies []*net.IPNet) string {
	// Check if the immediate peer is a trusted proxy
	peer := r.RemoteAddr
	if idx := last(peer, ':'); idx != -1 {
		peer = peer[:idx]
	}
	isTrusted := len(trustedProxies) == 0 || isTrustedPeer(peer, trustedProxies)

	// Check X-Forwarded-For first (behind proxy)
	if isTrusted {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// Take the first IP (original client)
			parts := splitIP(xff)
			if len(parts) > 0 {
				return strings.TrimSpace(parts[0])
			}
		}

		// Check X-Real-IP
		if xri := r.Header.Get("X-Real-IP"); xri != "" {
			return strings.TrimSpace(xri)
		}
	}

	// Fall back to RemoteAddr
	ip := r.RemoteAddr
	if idx := last(ip, ':'); idx != -1 {
		return ip[:idx]
	}
	return ip
}

// isTrustedPeer checks if the given IP is within any of the trusted CIDR ranges.
func isTrustedPeer(ipStr string, trusted []*net.IPNet) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, cidr := range trusted {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

func splitIP(s string) []string {
	result := make([]string, 0, 1)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			result = append(result, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		result = append(result, s[start:])
	}
	return result
}

func last(s string, c byte) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == c {
			return i
		}
	}
	return -1
}
