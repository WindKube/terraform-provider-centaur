package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// APIError is a non-2xx Console response, decoded from its
// {"error": {"message", "details"}} envelope when present.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Message    string
	Details    map[string][]string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.StatusCode)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Centaur %s %s returned %d: %s", e.Method, e.Path, e.StatusCode, msg)
	fields := make([]string, 0, len(e.Details))
	for f := range e.Details {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	for _, f := range fields {
		fmt.Fprintf(&b, "; %s %s", f, strings.Join(e.Details[f], ", "))
	}
	return b.String()
}

func newAPIError(method, path string, status int, body []byte) *APIError {
	e := &APIError{Method: method, Path: path, StatusCode: status}
	var env struct {
		Error struct {
			Message string              `json:"message"`
			Details map[string][]string `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil && env.Error.Message != "" {
		e.Message = env.Error.Message
		e.Details = env.Error.Details
	} else {
		e.Message = strings.TrimSpace(string(body))
	}
	return e
}

// IsNotFound reports whether err is a 404 from the Console.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}
