package goredisratelimiter

// Machine-readable error codes carried by [Error].
const (
	// CodeInvalidConfig marks a rejected Config.
	CodeInvalidConfig = "invalid_config"
	// CodeRedisError marks a failed Redis command or an unusable script reply.
	CodeRedisError = "redis_error"
	// CodeBlankKey marks a missing or blank rate limit key.
	CodeBlankKey = "blank_key"
	// CodeKeyTooLong marks a key longer than MaxKeyLength.
	CodeKeyTooLong = "key_too_long"
	// CodeInvalidCost marks a cost below 1.
	CodeInvalidCost = "invalid_cost"
)

// Error is the base error type returned by this library. Code is a stable,
// machine-readable identifier; Message never contains key material or more
// than 200 characters of input.
type Error struct {
	Code    string
	Message string
	Err     error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Unwrap returns the wrapped cause, if any.
func (e *Error) Unwrap() error {
	return e.Err
}

// Is reports whether target is an *Error with the same Code, so callers can
// match any error of this library against the sentinels below with errors.Is.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && e.Code == t.Code
}

// ErrInvalidConfig is returned by New when Config is unusable.
var ErrInvalidConfig = &Error{Code: CodeInvalidConfig, Message: "goredisratelimiter: invalid configuration"}

// ErrRedisError wraps every Redis failure returned by Allow.
var ErrRedisError = &Error{Code: CodeRedisError, Message: "goredisratelimiter: redis command failed"}

// ErrBlankKey is returned when a rate limit key is missing or blank.
var ErrBlankKey = &Error{Code: CodeBlankKey, Message: "goredisratelimiter: key is blank"}

// ErrKeyTooLong is returned when a key exceeds MaxKeyLength.
var ErrKeyTooLong = &Error{Code: CodeKeyTooLong, Message: "goredisratelimiter: key is too long"}

// ErrInvalidCost is returned when cost is below 1.
var ErrInvalidCost = &Error{Code: CodeInvalidCost, Message: "goredisratelimiter: cost must be at least 1"}
