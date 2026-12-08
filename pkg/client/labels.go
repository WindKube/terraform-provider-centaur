package client

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// Labels are scalar-valued upstream; numbers and booleans are read back as strings.
type Labels map[string]string

func (l *Labels) UnmarshalJSON(b []byte) error {
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	out := make(Labels, len(raw))
	for k, v := range raw {
		switch v := v.(type) {
		case string:
			out[k] = v
		case bool:
			out[k] = strconv.FormatBool(v)
		case float64:
			out[k] = strconv.FormatFloat(v, 'f', -1, 64)
		case nil:
			out[k] = ""
		default:
			return fmt.Errorf("label %q is not a scalar", k)
		}
	}
	*l = out
	return nil
}
