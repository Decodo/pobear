package provider

import (
	"text/template/parse"

	"github.com/Decodo/pobear/pkg/utils"
)

func parseInput(m map[string]any, field string) (string, *ValidationError) {
	raw, ok := m["input"]
	if !ok {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", utils.Errorf(field, "`%s` must be one of `url`, `query`, got %v", field, raw)
	}
	if err := utils.EnumField(field, s, InputURL, InputQuery); err != nil {
		return "", err
	}
	return s, nil
}

func ResolvedInput(input string) string {
	if input == "" {
		return InputURL
	}
	return input
}

func forbiddenVariable(input string) string {
	if ResolvedInput(input) == InputQuery {
		return "URL"
	}
	return "Query"
}

func usesVariable(node parse.Node, name string) bool {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return false
		}
		for _, child := range n.Nodes {
			if usesVariable(child, name) {
				return true
			}
		}
	case *parse.ActionNode:
		return usesVariable(n.Pipe, name)
	case *parse.PipeNode:
		if n == nil {
			return false
		}
		for _, cmd := range n.Cmds {
			if usesVariable(cmd, name) {
				return true
			}
		}
	case *parse.CommandNode:
		for _, arg := range n.Args {
			if usesVariable(arg, name) {
				return true
			}
		}
	case *parse.ChainNode:
		return usesVariable(n.Node, name)
	case *parse.FieldNode:
		return len(n.Ident) > 0 && n.Ident[0] == name
	case *parse.VariableNode:
		return len(n.Ident) > 1 && n.Ident[0] == "$" && n.Ident[1] == name
	case *parse.IfNode:
		return usesVariable(n.Pipe, name) || usesVariable(n.List, name) || usesVariable(n.ElseList, name)
	case *parse.RangeNode:
		return usesVariable(n.Pipe, name) || usesVariable(n.List, name) || usesVariable(n.ElseList, name)
	case *parse.WithNode:
		return usesVariable(n.Pipe, name) || usesVariable(n.List, name) || usesVariable(n.ElseList, name)
	case *parse.TemplateNode:
		return usesVariable(n.Pipe, name)
	}
	return false
}
