package shell

import "strings"

// assignKeywords may precede a variable assignment in the same command
// fragment, as in "if ...; then runner=(pre-commit); fi" or "local cmd=...".
var assignKeywords = []string{"then", "else", "do", "local", "export", "readonly"}

// recordAssignment tracks simple literal scalar and array variable assignments
// (e.g. runner=(uv run pre-commit) or runner="pre-commit") within a single
// script, clearing a variable when it is reassigned dynamically.
func recordAssignment(vars map[string]string, command string) {
	s := strings.TrimSpace(command)
	for {
		trimmed := stripLeadingKeyword(s)
		if trimmed == s {
			break
		}
		s = trimmed
	}
	eq := strings.IndexByte(s, '=')
	if eq <= 0 {
		return
	}
	name, appendOp := s[:eq], false
	if strings.HasSuffix(name, "+") {
		name, appendOp = name[:len(name)-1], true
	}
	if !isShellIdent(name) {
		return
	}
	rhs := s[eq+1:]

	if strings.HasPrefix(rhs, "(") {
		rhs = strings.TrimSpace(rhs)
		if !strings.HasSuffix(rhs, ")") {
			return
		}
		inner := rhs[1 : len(rhs)-1]
		if strings.ContainsAny(inner, "$`;|&()\n") {
			delete(vars, name)
			return
		}
		var elems []string
		for _, word := range split(inner, false) {
			if unquoted := unquoteLiteral(word); unquoted != "" {
				elems = append(elems, unquoted)
			}
		}
		if len(elems) == 0 {
			delete(vars, name)
			return
		}
		joined := strings.Join(elems, " ")
		if appendOp {
			if prev, ok := vars[name]; ok {
				vars[name] = prev + " " + joined
			} else {
				delete(vars, name)
			}
			return
		}
		vars[name] = joined
		return
	}

	tokens := split(rhs, false)
	if len(tokens) > 1 {
		// Unquoted whitespace after the value means an inline env assignment
		// before a command (e.g. CI=1 make lint), not a standalone assignment.
		return
	}
	if len(tokens) == 0 || appendOp {
		delete(vars, name)
		return
	}
	token := tokens[0]
	if strings.ContainsAny(token, "$`;|&()\n") {
		delete(vars, name)
		return
	}
	val := strings.TrimSpace(unquoteLiteral(token))
	if val == "" || strings.ContainsAny(val, "$`;|&()\n") {
		delete(vars, name)
		return
	}
	vars[name] = val
}

// expandCommand substitutes a leading variable or array command invocation
// ("${runner[@]}", "$runner", etc.) when it was literally assigned earlier in
// the same script.
func expandCommand(command string, vars map[string]string) string {
	if len(vars) == 0 {
		return command
	}
	words := split(strings.TrimSpace(command), false)
	i := 0
	for i < len(words) && (conditions[words[i]] || words[i] == "sudo" || strings.Contains(words[i], "=")) {
		i++
	}
	if i >= len(words) {
		return command
	}
	name, ok := commandVarRef(words[i])
	if !ok {
		return command
	}
	val, exists := vars[name]
	if !exists {
		return command
	}
	words[i] = val
	return strings.Join(words, " ")
}

func commandVarRef(word string) (string, bool) {
	if len(word) >= 2 && word[0] == '"' && word[len(word)-1] == '"' {
		word = word[1 : len(word)-1]
	}
	if !strings.HasPrefix(word, "$") {
		return "", false
	}
	rest := word[1:]
	if strings.HasPrefix(rest, "{") && strings.HasSuffix(rest, "}") {
		inner := rest[1 : len(rest)-1]
		inner = strings.TrimSuffix(inner, "[@]")
		inner = strings.TrimSuffix(inner, "[*]")
		if isShellIdent(inner) {
			return inner, true
		}
		return "", false
	}
	if isShellIdent(rest) {
		return rest, true
	}
	return "", false
}

func stripLeadingKeyword(s string) string {
	for _, kw := range assignKeywords {
		if strings.HasPrefix(s, kw) && len(s) > len(kw) && (s[len(kw)] == ' ' || s[len(kw)] == '\t') {
			return strings.TrimSpace(s[len(kw):])
		}
	}
	return s
}

func unquoteLiteral(word string) string {
	if len(word) >= 2 && (word[0] == '"' || word[0] == '\'') && word[len(word)-1] == word[0] {
		return word[1 : len(word)-1]
	}
	return word
}

func isShellIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
		digit := c >= '0' && c <= '9'
		if i == 0 && !letter || i > 0 && !letter && !digit {
			return false
		}
	}
	return true
}
