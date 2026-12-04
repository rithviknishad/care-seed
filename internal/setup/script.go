package setup

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// seed_setup.py runs inside care-api with "manage.py shell -c", so it uses the Care that runs
// on the box, with no mount and no plug. It reads one JSON object on stdin and writes JSON Lines
// on stdout, each after a "@@seed " marker (Django and Care print other lines there too).
//
//go:embed seed_setup.py
var script string

const marker = "@@seed "

// Input is what the script reads.
type Input struct {
	Mode     string    `json:"mode"` // apply or team
	Template *Template `json:"template"`
	Answers  *Answers  `json:"answers,omitempty"`
	Password string    `json:"password,omitempty"`
	Aliases  []string  `json:"state_aliases,omitempty"`
	Facility string    `json:"facility,omitempty"` // team: the facility's id
	Members  []Member  `json:"members,omitempty"`
	Actor    string    `json:"actor,omitempty"` // team: the superuser who adds them
}

// Member is one person on the Setup Assistant's team screen.
type Member struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Role      string `json:"role"`
	Phone     string `json:"phone"`
	Gender    string `json:"gender"`
}

// ScriptError is a failure the script explained. Field names the answer at fault, if one is.
type ScriptError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Details string `json:"details"`
}

func (e *ScriptError) Error() string { return e.Message }

// Run runs the script and calls step for each step it starts and finishes. Its output carries
// tokens and passwords: never log it.
func Run(ctx context.Context, in Input, step func(id, state string)) (json.RawMessage, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "podman", "exec", "-i", "care-api", "python", "manage.py", "shell", "-c", script)
	cmd.Stdin = bytes.NewReader(body)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var result json.RawMessage
	var failure *ScriptError
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), marker)
		if !ok {
			continue
		}
		var ev struct {
			Event  string          `json:"event"`
			ID     string          `json:"id"`
			State  string          `json:"state"`
			Result json.RawMessage `json:"result"`
			ScriptError
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		switch ev.Event {
		case "step":
			if step != nil {
				step(ev.ID, ev.State)
			}
		case "result":
			result = ev.Result
		case "error":
			e := ev.ScriptError
			failure = &e
		}
	}
	waitErr := cmd.Wait()
	switch {
	case failure != nil:
		return nil, failure
	case result != nil:
		return result, nil
	case ctx.Err() != nil:
		return nil, ctx.Err()
	default:
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 && len(msg) > 4000 {
			msg = msg[len(msg)-4000:]
		}
		return nil, &ScriptError{Message: "The setup script stopped without an answer.", Details: fmt.Sprintf("%v\n%s", waitErr, msg)}
	}
}

// IsScriptError reports whether err came from the script, and returns it.
func IsScriptError(err error) (*ScriptError, bool) {
	var se *ScriptError
	ok := errors.As(err, &se)
	return se, ok
}
