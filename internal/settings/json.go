package settings

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// JSON settings are one scalar in a named top-level object, or at the top
// level with no section. Only the value's own text changes, so the file's
// other keys, order and spacing stay as its program wrote them.

// jsonFind returns where key's value is in contents, and its token. found is
// false when the file has no such key or it isn't a scalar.
func jsonFind(contents, section, key string) (start, end int, value interface{}, found bool, err error) {
	body := strings.TrimPrefix(contents, "\ufeff")
	shift := len(contents) - len(body)

	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()

	// want is the section to be in, then the key in it.
	want := []string{key}
	if section != "" {
		want = []string{section, key}
	}

	tok, err := dec.Token()
	if err != nil {
		return 0, 0, nil, false, err
	}
	if tok != json.Delim('{') {
		return 0, 0, nil, false, fmt.Errorf("not a JSON object")
	}

	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return 0, 0, nil, false, err
		}
		if name != want[0] {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return 0, 0, nil, false, err
			}
			continue
		}

		from := int(dec.InputOffset())
		value, err := dec.Token()
		if err != nil {
			return 0, 0, nil, false, err
		}
		if len(want) > 1 {
			if value != json.Delim('{') {
				return 0, 0, nil, false, nil
			}
			// Into the section, whose end is the end of the search.
			want = want[1:]
			continue
		}
		if _, nested := value.(json.Delim); nested {
			return 0, 0, nil, false, nil
		}

		to := int(dec.InputOffset())
		for from < to && strings.IndexByte(" \t\r\n:", body[from]) >= 0 {
			from++
		}
		return from + shift, to + shift, value, true, nil
	}
	return 0, 0, nil, false, nil
}

func readJSON(contents, section, key string) (string, bool, error) {
	_, _, value, found, err := jsonFind(contents, section, key)
	if err != nil || !found {
		return "", false, err
	}
	return fmt.Sprint(value), true, nil
}

// writeJSON sets an existing key. One the file doesn't have isn't added: the
// program that wrote the file knows which keys belong in it.
func writeJSON(contents, section, key, raw string, text bool) (string, error) {
	start, end, old, found, err := jsonFind(contents, section, key)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("the file has no %q", key)
	}
	// A choice between numbers stays a number.
	if _, number := old.(json.Number); number {
		if _, err := strconv.Atoi(raw); err != nil {
			return "", fmt.Errorf("%q is a number in the file, and %q isn't one", key, raw)
		}
		text = false
	}
	if text {
		quoted, err := json.Marshal(raw)
		if err != nil {
			return "", err
		}
		raw = string(quoted)
	}

	updated := contents[:start] + raw + contents[end:]
	if !json.Valid([]byte(strings.TrimPrefix(updated, "\ufeff"))) {
		return "", fmt.Errorf("the file isn't valid JSON")
	}
	return updated, nil
}
