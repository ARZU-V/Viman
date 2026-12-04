package dockerfile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	pty "github.com/aymanbagabas/go-pty"
)

// ErrDockerInitUnavailable means the docker CLI or its init plugin is missing
// (docker init ships with Docker Desktop, not plain Docker Engine).
var ErrDockerInitUnavailable = errors.New("docker init is not available")

const (
	// How long the output must be quiet before we treat it as "waiting for an
	// answer" and press Enter.
	promptIdle = 900 * time.Millisecond
	// Safety limits: if docker init keeps asking (e.g. a question with no
	// default) we give up and let the built-in generator take over.
	maxAnswers  = 25
	initTimeout = 2 * time.Minute
)

// runDockerInit runs `docker init` in dir and accepts every default it
// proposes. docker init only works on a terminal (it refuses with "input
// device is not a TTY" otherwise) and has no --yes flag, so we start it in a
// pseudo-terminal and press Enter whenever it stops to ask something. Its
// defaults come from detecting the project (package.json, go.mod, ...).
//
// One question has no default: "What port does your server listen on?".
// That one is answered with port.
func runDockerInit(ctx context.Context, dir, port string, log func(string)) error {
	docker, err := exec.LookPath("docker")
	if err != nil {
		return ErrDockerInitUnavailable
	}
	// Cheap check that the init plugin exists; works without a terminal.
	if out, err := exec.CommandContext(ctx, docker, "init", "--version").CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", ErrDockerInitUnavailable, strings.TrimSpace(string(out)))
	}

	ctx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()

	term, err := pty.New()
	if err != nil {
		return fmt.Errorf("open pseudo-terminal: %w", err)
	}
	defer term.Close()
	_ = term.Resize(120, 40)

	cmd := term.CommandContext(ctx, docker, "init")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start docker init: %w", err)
	}

	output := make(chan []byte, 64)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := term.Read(buf)
			if n > 0 {
				output <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				close(output)
				return
			}
		}
	}()

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	var transcript strings.Builder
	idle := time.NewTimer(promptIdle)
	defer idle.Stop()
	answers := 0

	for {
		select {
		case chunk, ok := <-output:
			if !ok {
				output = nil // pty closed; wait for the process
				continue
			}
			transcript.Write(chunk)
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(promptIdle)

		case <-idle.C:
			if answers >= maxAnswers {
				cancel()
				<-exited // make sure the process is gone before returning
				return fmt.Errorf("docker init kept asking questions (%d answered); last screen: %s", answers, lastLines(transcript.String(), 8))
			}
			question, rejected := currentQuestion(transcript.String())
			if rejected >= 2 && !strings.Contains(strings.ToLower(question), "port") {
				// Pressing Enter keeps failing: a required question we have
				// no answer for. Stop and fall back to the built-in generator.
				cancel()
				<-exited
				return fmt.Errorf("docker init needs an answer to %q", question)
			}
			reply := "\r" // Enter: accept the default
			if strings.Contains(strings.ToLower(question), "port") {
				reply = port + "\r"
			}
			if _, err := io.WriteString(term, reply); err != nil {
				return fmt.Errorf("answer docker init: %w", err)
			}
			answers++
			idle.Reset(promptIdle)

		case err := <-exited:
			logQuestions(transcript.String(), log)
			if ctx.Err() != nil {
				return fmt.Errorf("docker init timed out after %s", initTimeout)
			}
			if err != nil {
				return fmt.Errorf("docker init failed: %w: %s", err, lastLines(transcript.String(), 3))
			}
			if _, statErr := os.Stat(filepath.Join(dir, "Dockerfile")); statErr != nil {
				return fmt.Errorf("docker init finished but wrote no Dockerfile: %s", lastLines(transcript.String(), 3))
			}
			return nil
		}
	}
}

// currentQuestion returns the last question on screen and how many times in a
// row docker init has rejected an answer to it ("Value is required").
func currentQuestion(raw string) (string, int) {
	lines := strings.Split(clean(raw), "\n")
	question, first := "", -1
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "?") {
			// "? What port does your server listen on? 3000" → the question.
			q := strings.TrimSpace(strings.TrimPrefix(l, "?"))
			if k := strings.Index(q, "?"); k >= 0 {
				q = q[:k+1]
			}
			question = q
			break
		}
	}
	if question == "" {
		return "", 0
	}
	// Count "Value is required" rejections since the question first appeared.
	for i, l := range lines {
		if strings.Contains(l, question) {
			first = i
			break
		}
	}
	rejected := 0
	for _, l := range lines[first:] {
		if strings.Contains(l, "Sorry, your reply was invalid") {
			rejected++
		}
	}
	return question, rejected
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07|\x1b[()][A-Z0-9]`)

// clean strips terminal colour/cursor codes so the transcript is readable.
func clean(s string) string {
	s = ansi.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

var (
	// "? What port does your server listen on? 3000"
	questionRe = regexp.MustCompile(`\?\s+([A-Z][^?\n]*\?)[ \t]*([^?✔\n]*)`)
	nonLetters = regexp.MustCompile(`[^A-Za-z]`)
	createdRe  = regexp.MustCompile(`✔\s*Created\s*→\s*(\S+)`)
)

// logQuestions reports each question docker init asked with the answer it
// ended up with, plus the files it created. The prompt UI redraws the same
// line many times, so the last answer seen for a question wins.
func logQuestions(raw string, log func(string)) {
	if log == nil {
		return
	}
	text := clean(raw)

	answers := map[string]string{}
	label := map[string]string{}
	var order []string
	for _, m := range questionRe.FindAllStringSubmatch(text, -1) {
		q := strings.Join(strings.Fields(m[1]), " ")
		a := strings.TrimSpace(m[2])
		// Redraws can differ in spacing or invisible characters, so match
		// questions on their letters only.
		key := strings.ToLower(nonLetters.ReplaceAllString(q, ""))
		if _, ok := label[key]; !ok {
			order = append(order, key)
			label[key] = q
		}
		if a != "" && !strings.HasPrefix(a, "[") && !strings.HasPrefix(a, "(") {
			answers[key] = a
		}
	}
	for _, key := range order {
		q, a := label[key], answers[key]
		if a == "" {
			a = "(default)"
		}
		log(fmt.Sprintf("docker init: %s → %s", q, a))
	}

	var created []string
	for _, m := range createdRe.FindAllStringSubmatch(text, -1) {
		created = append(created, strings.TrimRight(m[1], "→"))
	}
	if len(created) > 0 {
		log("docker init created: " + strings.Join(created, ", "))
	}
}

func lastLines(raw string, n int) string {
	var lines []string
	for _, l := range strings.Split(clean(raw), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}
