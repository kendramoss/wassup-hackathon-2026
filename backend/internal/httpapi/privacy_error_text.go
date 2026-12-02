package httpapi

import (
	"net/http"
	"strings"
)

// fixedErrorText says what a plain API error means (#1286) without the
// handler's own message, which can quote what the caller sent. It is built
// from the status, the error code and invalidReason's fixed field codes only.
// "" keeps the generic text.
func fixedErrorText(status int, code, msg string) (string, map[string]any) {
	switch {
	case status == http.StatusBadRequest && code == "invalid_input":
		var fields []string
		for _, f := range strings.Split(invalidReason(msg), "+") {
			if f != "other" && invalidReasonRE.MatchString(f) {
				fields = append(fields, f)
			}
		}
		if len(fields) == 0 {
			return "invalid input", nil
		}
		return "invalid input: " + strings.Join(fields, ", "), map[string]any{"fields": fields}
	case status == http.StatusUnauthorized:
		return "sign in, or send a valid API key", nil
	case status == http.StatusForbidden && code == "forbidden":
		return "your role or API key does not allow this", nil
	case status == http.StatusNotFound:
		return "not found", nil
	case status == http.StatusMethodNotAllowed:
		return "method not allowed", nil
	}
	return "", nil
}
