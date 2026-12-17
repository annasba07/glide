package agent

import (
	"errors"
	"strings"
)

const maxLocalSteps = 5

// LocalCommands recognizes an entire direct request before any capture.
// A nil slice with no error means the user needs a planner. Once an explicit
// local sequence starts, no suffix can silently turn it into a model prompt.
func LocalCommands(task string) ([]Action, error) {
	task = strings.TrimSpace(task)
	var commands []Action
	for {
		part, tail, more := splitThen(task)
		cmd, local, err := Instant(part)
		if err != nil {
			return nil, err
		}
		if len(commands) == 0 && !local {
			return nil, nil
		}
		if !local || (len(commands) > 0 && strings.HasPrefix(part, "/")) {
			return nil, errors.New("use simple local commands after “then” or run separate tasks")
		}
		for _, prev := range commands {
			if (prev.Op == "fill") != (cmd.Op == "fill") {
				return nil, errors.New("run named field edits separately from other commands")
			}
			if cmd.Op == "fill" && strings.EqualFold(cmd.Field, prev.Field) {
				return nil, errors.New("name each field only once")
			}
		}
		commands = append(commands, cmd)
		if !more {
			if len(commands) > 1 {
				var signed []string
				for _, command := range commands {
					if command.Op != "set" {
						continue
					}
					one, e := goals(command.Text)
					if e != nil {
						return nil, e
					}
					sign := "+"
					if !one[0].On {
						sign = "-"
					}
					signed = append(signed, sign+one[0].Label)
				}
				if len(signed) > 0 {
					if len(signed) != len(commands) {
						return nil, errors.New("run check and uncheck separately from other commands")
					}
					all, e := States(signed...)
					if e != nil {
						return nil, e
					}
					return []Action{all}, nil
				}
			}
			return commands, nil
		}
		if len(commands) == maxLocalSteps {
			return nil, errors.New("use up to five local commands in one request")
		}
		task = tail
	}
}

// Quoted labels and text can contain "then". Unquoted typing always consumes
// the remaining text literally. Slash commands always stand alone.
func splitThen(task string) (part, tail string, more bool) {
	if strings.HasPrefix(task, "/") || len(task) >= 5 && strings.EqualFold(task[:5], "type ") && !strings.HasPrefix(strings.TrimSpace(task[5:]), `"`) {
		return task, "", false
	}
	quoted := false
	for i := 0; i+5 <= len(task); i++ {
		switch task[i] {
		case '\\':
			if quoted {
				i++
			}
		case '"':
			quoted = !quoted
		case ' ':
			if quoted || !strings.EqualFold(task[i+1:i+5], "then") || (i+5 < len(task) && task[i+5] != ' ') {
				continue
			}
			head := strings.TrimSpace(task[:i])
			if n := len(head); n >= 4 && strings.EqualFold(head[n-4:], " and") {
				head = strings.TrimSpace(head[:n-4])
			}
			return strings.TrimSpace(strings.TrimSuffix(head, ",")), strings.TrimSpace(task[i+5:]), true
		}
	}
	return task, "", false
}
