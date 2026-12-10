package provider

import (
	"fmt"
	"text/template"

	"github.com/Decodo/pobear/pkg/utils"
)

func parseRequest(root map[string]any, prefix, input string, required bool) (Request, *ValidationError) {
	raw, ok := root["request"]
	if !ok {
		if required {
			return Request{}, utils.Errorf(prefix+"request", "`%srequest` is required", prefix)
		}
		return Request{}, nil
	}
	m, err := utils.AsMapping(raw, prefix+"request", "body", "query")
	if err != nil {
		return Request{}, err
	}

	var body map[string]any
	if v, ok := m["body"]; ok {
		b, ok := v.(map[string]any)
		if !ok {
			return Request{}, utils.Errorf(prefix+"request.body", "`%srequest.body` must be a mapping", prefix)
		}
		if err := validateRequestBody(b, prefix, input); err != nil {
			return Request{}, err
		}
		body = b
	}

	var query map[string]any
	if v, ok := m["query"]; ok {
		q, ok := v.(map[string]any)
		if !ok {
			return Request{}, utils.Errorf(prefix+"request.query", "`%srequest.query` must be a mapping", prefix)
		}
		if err := validateRequestQuery(q, prefix, input); err != nil {
			return Request{}, err
		}
		query = q
	}

	return Request{Body: body, Query: query}, nil
}

func validateRequestBody(m map[string]any, prefix, input string) *ValidationError {
	for _, k := range utils.SortedKeys(m) {
		v := m[k]
		field := fmt.Sprintf("%srequest.body.%s", prefix, k)
		if v == nil {
			return utils.Errorf(field, "`%s` must not be null", field)
		}
		if s, ok := v.(string); ok {
			if err := validateTemplate(s, field, input); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRequestQuery(m map[string]any, prefix, input string) *ValidationError {
	for _, k := range utils.SortedKeys(m) {
		v := m[k]
		field := fmt.Sprintf("%srequest.query.%s", prefix, k)
		switch t := v.(type) {
		case string:
			if err := validateTemplate(t, field, input); err != nil {
				return err
			}
		case bool, int, float64, nil:
		case []any:
			return utils.Errorf(field, "`%s` must be a scalar, got a list", field)
		case map[string]any:
			return utils.Errorf(field, "`%s` must be a scalar, got a map", field)
		default:
			return utils.Errorf(field, "`%s` must be a scalar, got %T", field, v)
		}
	}
	return nil
}

func validateTemplate(s, field, input string) *ValidationError {
	tmpl, err := template.New("").Parse(s)
	if err != nil {
		return utils.Errorf(field, "`%s` is not a valid template: %q", field, s)
	}
	if v := forbiddenVariable(input); tmpl.Tree != nil && usesVariable(tmpl.Root, v) {
		return utils.Errorf(field, "`%s` uses `.%s`, but this request's `input` is `%s`", field, v, ResolvedInput(input))
	}
	return nil
}
