package dashamail

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// String supplies a string parameter, including an explicit empty string.
func String(s string) *string { return &s }

func invalidParam(key string) error { return fmt.Errorf("dashamail: missing or inconsistent %s", key) }

// JSONText encodes a structured value for parameters documented as a JSON string.
func JSONText(v any) (string, error) { b, err := json.Marshal(v); return string(b), err }

// Boolean accepts a JSON boolean or the documented binary flag forms.
type Boolean bool

func (b *Boolean) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "1", "true", `"1"`:
		*b = true
	case "0", "false", `"0"`:
		*b = false
	case "null":
		return nil
	default:
		return fmt.Errorf("dashamail: invalid boolean")
	}
	return nil
}

// Number accepts numeric and quoted-decimal values.
type Number float64

func (n *Number) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		data = []byte(text)
	}
	var v float64
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("dashamail: invalid number")
	}
	*n = Number(v)
	return nil
}

// BatchMember describes an accepted address in the synchronous import result.
type BatchMember struct {
	ID    Integer `json:"id"`
	Email string  `json:"email"`
}

// AcceptedMembers decodes the JSON-in-a-string batch response. Inspect rejection counters separately.
func (d AddMembersBatchData) AcceptedMembers() ([]BatchMember, error) {
	if strings.TrimSpace(d.Members) == "" {
		return nil, nil
	}
	var members []BatchMember
	if err := json.Unmarshal([]byte(d.Members), &members); err != nil {
		return nil, err
	}
	return members, nil
}

// AcceptedIDs splits the comma-separated IDs reported by the batch endpoint.
func (d AddMembersBatchData) AcceptedIDs() ([]int64, error) {
	if d.MemberIDs == "" {
		return nil, nil
	}
	values := strings.Split(d.MemberIDs, ",")
	result := make([]int64, 0, len(values))
	for _, part := range values {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil {
			return nil, err
		}
		if id <= 0 {
			return nil, invalidParam("member_ids")
		}
		result = append(result, id)
	}
	return result, nil
}
