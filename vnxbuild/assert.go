package vnxbuild

import "fmt"

// The rule sets and the data type entry are built here as nested maps. These
// read them back with each type checked (audit N5): a value of the wrong
// type is an error naming what was read, never a zero value.

func asMap(v any, what string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is %T, not an object", what, v)
	}
	return m, nil
}

func asList(v any, what string) ([]any, error) {
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s is %T, not a list", what, v)
	}
	return l, nil
}

func asString(v any, what string) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s is %T, not a string", what, v)
	}
	return s, nil
}

// optional reads m[key] with get when present; absent, it is the zero value
// (an optional field the rule does not set).
func optional[T any](m map[string]any, key, what string, get func(any, string) (T, error)) (T, error) {
	var zero T
	v, ok := m[key]
	if !ok {
		return zero, nil
	}
	return get(v, what+" "+key)
}

// required reads m[key] with get; absent is an error.
func required[T any](m map[string]any, key, what string, get func(any, string) (T, error)) (T, error) {
	var zero T
	v, ok := m[key]
	if !ok {
		return zero, fmt.Errorf("%s has no %q", what, key)
	}
	return get(v, what+" "+key)
}

func asBool(v any, what string) (bool, error) {
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s is %T, not a bool", what, v)
	}
	return b, nil
}
