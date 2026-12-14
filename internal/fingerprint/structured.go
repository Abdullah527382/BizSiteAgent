package fingerprint

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
)

// enrichStructuredBusiness accepts only one explicitly typed LocalBusiness from
// the fetched page. It does not interpret remote contexts or follow references.
func enrichStructuredBusiness(candidate *discovery.Candidate, body string, page *url.URL) {
	var businesses []map[string]any
	scripts := 0
	ambiguous := false
	scanTags(body, nil, func(attrs map[string]string, content string) {
		if !strings.EqualFold(strings.TrimSpace(attrs["type"]), "application/ld+json") || attrs["src"] != "" {
			return
		}
		scripts++
		if scripts > 16 || len(content) > 64<<10 {
			ambiguous = true
			return
		}
		decoder := json.NewDecoder(strings.NewReader(content))
		decoder.UseNumber()
		value, err := readJSONValue(decoder, 0)
		if err != nil {
			ambiguous = true
			return
		}
		if _, err := decoder.Token(); err != io.EOF {
			ambiguous = true
			return
		}
		collectBusinesses(value, false, 0, &businesses)
	})
	if ambiguous || len(businesses) != 1 {
		return
	}
	business := businesses[0]
	if raw, exists := business["url"]; exists {
		site, ok := raw.(string)
		if !ok || !sameBusinessSite(page, site) {
			return
		}
	}
	if raw, exists := business["@id"]; exists {
		id, ok := raw.(string)
		if !ok || (!strings.HasPrefix(id, "_:") && !sameBusinessSite(page, id)) {
			return
		}
	}
	if candidate.Name == "" {
		candidate.Name = safePublicLabel(business["name"], 120)
	}
	if candidate.Location == "" {
		if address, ok := business["address"].(map[string]any); ok {
			// A nested context could redefine addressLocality.
			if _, redefined := address["@context"]; !redefined {
				candidate.Location = safePublicLabel(address["addressLocality"], 100)
			}
		}
	}
	if candidate.Phone == "" {
		candidate.Phone = safeTelephone(business["telephone"])
	}
}

func sameBusinessSite(page *url.URL, raw string) bool {
	if raw == "" || len(raw) > 8192 {
		return false
	}
	ref, err := url.Parse(raw)
	if err != nil || ref.User != nil {
		return false
	}
	target, err := safeURL(page.ResolveReference(ref).String())
	return err == nil && sameOrigin(page, target)
}

func collectBusinesses(value any, schemaContext bool, depth int, out *[]map[string]any) {
	if depth > 16 || len(*out) > 1 {
		return
	}
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			collectBusinesses(item, schemaContext, depth+1, out)
		}
	case map[string]any:
		if context, exists := v["@context"]; exists {
			s, ok := context.(string)
			schemaContext = ok && (s == "https://schema.org" || s == "https://schema.org/" || s == "http://schema.org" || s == "http://schema.org/")
		}
		if schemaContext && isLocalBusiness(v["@type"]) {
			*out = append(*out, v)
		}
		if graph, exists := v["@graph"]; exists {
			collectBusinesses(graph, schemaContext, depth+1, out)
		}
	}
}

func isLocalBusiness(value any) bool {
	switch v := value.(type) {
	case string:
		return v == "LocalBusiness" || v == "https://schema.org/LocalBusiness" || v == "http://schema.org/LocalBusiness"
	case []any:
		for _, item := range v {
			if isLocalBusiness(item) {
				return true
			}
		}
	}
	return false
}

func safePublicLabel(value any, maxRunes int) string {
	s, ok := value.(string)
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxRunes*4 || utf8.RuneCountInString(s) > maxRunes || strings.ContainsAny(s, "@<>") {
		return ""
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\uFFFD' {
			return ""
		}
	}
	return s
}

func safeTelephone(value any) string {
	s, ok := value.(string)
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > 32 {
		return ""
	}
	digits, balance := 0, 0
	for index, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' && index == 0:
		case r == '(':
			balance++
			if balance > 1 {
				return ""
			}
		case r == ')':
			balance--
			if balance < 0 {
				return ""
			}
		case r == ' ' || r == '-' || r == '.':
		default:
			return ""
		}
	}
	if digits < 7 || digits > 15 || balance != 0 {
		return ""
	}
	return s
}

// readJSONValue rejects duplicate keys, excessive nesting and trailing data.
func readJSONValue(dec *json.Decoder, depth int) (any, error) {
	if depth > 32 {
		return nil, errors.New("JSON nesting limit exceeded")
	}
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, composite := token.(json.Delim)
	if !composite {
		return token, nil
	}
	switch delim {
	case '{':
		obj := map[string]any{}
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("invalid object key")
			}
			if _, exists := obj[key]; exists {
				return nil, errors.New("duplicate object key")
			}
			value, err := readJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			obj[key] = value
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return nil, errors.New("invalid object")
		}
		return obj, nil
	case '[':
		var array []any
		for dec.More() {
			value, err := readJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			return nil, errors.New("invalid array")
		}
		return array, nil
	default:
		return nil, errors.New("invalid JSON value")
	}
}
