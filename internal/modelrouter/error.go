package modelrouter

import (
	"context"
	"errors"
	"net"
	"strings"

	"deepseek-orca/internal/provider"
)

// FailClass buckets an upstream error for cooling + failover decisions.
type FailClass string

const (
	FailNone        FailClass = ""
	FailRateLimit   FailClass = "rate_limit"
	FailTimeout     FailClass = "timeout"
	FailServer      FailClass = "server_error"
	FailAuth        FailClass = "auth"
	FailQuota       FailClass = "quota"
	FailNotFound    FailClass = "model_not_found"
	FailPermission  FailClass = "permission"
	FailEmpty       FailClass = "empty_content"
	FailConnect     FailClass = "connect"
	FailCancelled   FailClass = "cancelled"
	FailOther       FailClass = "other"
	FailStreamed    FailClass = "streamed" // tokens already emitted — do not transparent-switch
)

// ClassifyError maps a provider/agent error into a FailClass.
func ClassifyError(err error) FailClass {
	if err == nil {
		return FailNone
	}
	if errors.Is(err, context.Canceled) {
		return FailCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return FailTimeout
	}
	if provider.IsStreamInterrupted(err) {
		return FailConnect
	}
	var auth *provider.AuthError
	if errors.As(err, &auth) {
		return FailAuth
	}
	var api *provider.APIError
	if errors.As(err, &api) {
		switch {
		case api.Status == 429:
			return FailRateLimit
		case api.Status == 408:
			return FailTimeout
		case api.Status == 401 || api.Status == 403:
			return FailAuth
		case api.Status == 402:
			return FailQuota
		case api.Status == 404:
			return FailNotFound
		case api.Status >= 500:
			return FailServer
		default:
			msg := strings.ToLower(api.Body)
			switch {
			case strings.Contains(msg, "quota") || strings.Contains(msg, "insufficient") || strings.Contains(msg, "balance"):
				return FailQuota
			case strings.Contains(msg, "permission") || strings.Contains(msg, "not allowed"):
				return FailPermission
			case strings.Contains(msg, "model") && (strings.Contains(msg, "not found") || strings.Contains(msg, "does not exist")):
				return FailNotFound
			default:
				return FailOther
			}
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return FailTimeout
		}
		return FailConnect
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "empty") && strings.Contains(msg, "answer"):
		return FailEmpty
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
		return FailTimeout
	case strings.Contains(msg, "429") || strings.Contains(msg, "rate limit"):
		return FailRateLimit
	default:
		return FailOther
	}
}

// ShouldFailover reports whether the router may try the next candidate.
// streamedContent=true means the model already produced visible tokens.
func ShouldFailover(err error, streamedContent bool) bool {
	if streamedContent {
		return false
	}
	switch ClassifyError(err) {
	case FailCancelled, FailNone:
		return false
	case FailRateLimit, FailTimeout, FailServer, FailAuth, FailQuota, FailNotFound,
		FailPermission, FailEmpty, FailConnect, FailOther:
		return true
	default:
		return true
	}
}

// CoolingFor returns the cooling action for a failure class.
// unavailable models stay out until a health check clears them.
func CoolingFor(fc FailClass) (status ModelStatus, coolSeconds int) {
	switch fc {
	case FailRateLimit:
		return StatusCooling, 60
	case FailTimeout, FailServer, FailConnect, FailEmpty:
		return StatusCooling, 30
	case FailAuth, FailNotFound, FailPermission:
		return StatusUnavailable, 0
	case FailQuota:
		return StatusUnavailable, 0
	default:
		return StatusCooling, 20
	}
}
