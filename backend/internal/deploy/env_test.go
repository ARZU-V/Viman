package deploy

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func deployEnv(t *testing.T, s *Service, env *[]EnvVar) Deployment {
	t.Helper()
	d, err := s.Deploy(context.Background(), Request{Name: "api", CloneURL: "https://github.com/me/api.git", ContainerPort: "8080", Env: env})
	if err != nil {
		t.Fatal(err)
	}
	return waitDone(t, s, d.ID)
}

func TestEnvInjectedAndSecretsKept(t *testing.T) {
	rt := newFakeRuntime()
	s, _ := newTestService(t, rt)

	d := deployEnv(t, s, &[]EnvVar{
		{Key: "NODE_ENV", Value: "production"},
		{Key: "DATABASE_URL", Value: "postgres://u:hunter2@db/app", Secret: true},
		{Key: "", Value: ""}, // blank form row is ignored
	})
	want := []string{"DATABASE_URL=postgres://u:hunter2@db/app", "NODE_ENV=production"}
	if !reflect.DeepEqual(rt.env, want) {
		t.Fatalf("container env = %v, want %v", rt.env, want)
	}

	// The log names the variables but never prints a value.
	full, _ := s.store.DeploymentWithLogs(d.ID, 0)
	var all strings.Builder
	for _, l := range full.Logs {
		all.WriteString(l.Text + "\n")
	}
	if !strings.Contains(all.String(), "DATABASE_URL, NODE_ENV") || strings.Contains(all.String(), "hunter2") {
		t.Fatalf("log must list keys and hide values:\n%s", all.String())
	}

	// The API view blanks secrets.
	stored, _ := s.store.Env("api")
	masked := MaskSecrets(stored)
	if masked[0].Key != "DATABASE_URL" || masked[0].Value != "" || masked[1].Value != "production" {
		t.Fatalf("masked = %+v", masked)
	}

	// Redeploy: keep the secret without resending it, change the other one.
	deployEnv(t, s, &[]EnvVar{
		{Key: "DATABASE_URL", Secret: true, Keep: true},
		{Key: "NODE_ENV", Value: "staging"},
	})
	want = []string{"DATABASE_URL=postgres://u:hunter2@db/app", "NODE_ENV=staging"}
	if !reflect.DeepEqual(rt.env, want) {
		t.Fatalf("after keep: env = %v, want %v", rt.env, want)
	}

	// A redeploy that sends no env leaves it alone.
	deployEnv(t, s, nil)
	if !reflect.DeepEqual(rt.env, want) {
		t.Fatalf("nil env changed it: %v", rt.env)
	}

	// An empty list clears it.
	deployEnv(t, s, &[]EnvVar{})
	if len(rt.env) != 0 {
		t.Fatalf("empty env not cleared: %v", rt.env)
	}
}

func TestEnvValidation(t *testing.T) {
	s, _ := newTestService(t, newFakeRuntime())
	cases := map[string][]EnvVar{
		"is invalid":      {{Key: "1BAD", Value: "x"}},
		"is set twice":    {{Key: "A", Value: "1"}, {Key: "A", Value: "2"}},
		"no stored value": {{Key: "NEW", Keep: true}},
		"is invalid ":     {{Key: "has space", Value: "x"}},
	}
	for want, env := range cases {
		_, err := s.Deploy(context.Background(), Request{Name: "v", CloneURL: "https://x/y.git", Env: &env})
		var invalid ErrInvalid
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%v: err = %v, want ErrInvalid mentioning %q", env, err, want)
		}
	}
}
