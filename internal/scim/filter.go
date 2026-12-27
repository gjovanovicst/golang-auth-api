package scim

import (
	"fmt"
	"strings"
)

// parseUserFilter supports the documented SCIM filter subset:
//
//	userName/emails[.value] eq|ne|co|sw, active eq|ne, externalId eq|ne|co|sw,
//	displayName/name.formatted eq|ne|co|sw, name.givenName/name.familyName eq|ne|co|sw
//
// joined by "and". Anything else is rejected with invalidFilter.
func parseUserFilter(raw string) (UserQuery, *APIError) {
	q := UserQuery{}
	if strings.TrimSpace(raw) == "" {
		return q, nil
	}
	conditions, err := splitAnd(raw)
	if err != nil {
		return q, statusError(400, "invalidFilter", err.Error())
	}
	for _, condition := range conditions {
		attr, op, value, parseErr := parseCondition(condition)
		if parseErr != nil {
			return q, statusError(400, "invalidFilter", parseErr.Error())
		}
		switch strings.ToLower(attr) {
		case "id":
			q.ID = value
			q.IDOp = op
		case "username", "emails", "emails.value":
			q.Email = value
			q.EmailOp = op
		case "active":
			if op != "eq" && op != "ne" {
				return q, statusError(400, "invalidFilter", "active supports only eq/ne")
			}
			boolValue, ok := parseBoolValue(value)
			if !ok {
				return q, statusError(400, "invalidFilter", "active must be true or false")
			}
			if op == "ne" {
				boolValue = !boolValue
			}
			q.Active = &boolValue
		case "externalid":
			q.ExternalID = value
			q.ExternalIDOp = op
		case "displayname", "name.formatted":
			q.Name = value
			q.NameOp = op
		case "name.givenname":
			q.FirstName = value
			q.FirstNameOp = op
		case "name.familyname":
			q.LastName = value
			q.LastNameOp = op
		default:
			return q, statusError(400, "invalidFilter", fmt.Sprintf("unsupported filter attribute %q", attr))
		}
	}
	return q, nil
}

func parseGroupFilter(raw string) (GroupQuery, *APIError) {
	q := GroupQuery{}
	if strings.TrimSpace(raw) == "" {
		return q, nil
	}
	conditions, err := splitAnd(raw)
	if err != nil {
		return q, statusError(400, "invalidFilter", err.Error())
	}
	for _, condition := range conditions {
		attr, op, value, parseErr := parseCondition(condition)
		if parseErr != nil {
			return q, statusError(400, "invalidFilter", parseErr.Error())
		}
		switch strings.ToLower(attr) {
		case "id":
			q.ID = value
			q.IDOp = op
		case "displayname":
			q.DisplayName = value
			q.DisplayNameOp = op
		case "externalid":
			q.ExternalID = value
			q.ExternalIDOp = op
		default:
			return q, statusError(400, "invalidFilter", fmt.Sprintf("unsupported filter attribute %q", attr))
		}
	}
	return q, nil
}

func splitAnd(raw string) ([]string, error) {
	var parts []string
	var current strings.Builder
	inQuotes := false
	escaped := false
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if inQuotes {
			current.WriteRune(r)
			if escaped {
				escaped = false
				continue
			}
			if r == '\\' {
				escaped = true
				continue
			}
			if r == '"' {
				inQuotes = false
			}
			continue
		}
		if r == '"' {
			inQuotes = true
			current.WriteRune(r)
			continue
		}
		if i+5 <= len(runes) && strings.EqualFold(string(runes[i:i+5]), " and ") {
			parts = append(parts, strings.TrimSpace(current.String()))
			current.Reset()
			i += 4
			continue
		}
		if i+4 <= len(runes) && strings.EqualFold(string(runes[i:i+4]), " or ") {
			return nil, fmt.Errorf("the or operator is not supported")
		}
		current.WriteRune(r)
	}
	if inQuotes {
		return nil, fmt.Errorf("unterminated quoted value")
	}
	parts = append(parts, strings.TrimSpace(current.String()))
	for _, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("empty filter condition")
		}
	}
	return parts, nil
}

func parseCondition(condition string) (attr, op, value string, err error) {
	condition = strings.TrimSpace(condition)
	first := strings.IndexAny(condition, " \t")
	if first < 0 {
		return "", "", "", fmt.Errorf("malformed filter condition")
	}
	attr = strings.TrimSpace(condition[:first])
	rest := strings.TrimSpace(condition[first:])
	second := strings.IndexAny(rest, " \t")
	if second < 0 {
		return "", "", "", fmt.Errorf("malformed filter condition")
	}
	op = strings.ToLower(strings.TrimSpace(rest[:second]))
	switch op {
	case "eq", "ne", "co", "sw":
	default:
		return "", "", "", fmt.Errorf("unsupported filter operator %q", op)
	}
	rawValue := strings.TrimSpace(rest[second:])
	if strings.HasPrefix(rawValue, "\"") {
		if !strings.HasSuffix(rawValue, "\"") || len(rawValue) < 2 {
			return "", "", "", fmt.Errorf("unterminated quoted value")
		}
		value = strings.ReplaceAll(rawValue[1:len(rawValue)-1], "\\\"", "\"")
	} else {
		value = rawValue
	}
	if value == "" {
		return "", "", "", fmt.Errorf("filter value is empty")
	}
	return attr, op, value, nil
}

func parseBoolValue(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}
