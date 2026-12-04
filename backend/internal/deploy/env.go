package deploy

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// EnvVar is one environment variable of an app.
//
// Secret values are write-only: the API returns them with an empty Value.
// To keep a stored secret unchanged, send it back with Keep set instead of
// its value.
type EnvVar struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
	// Build makes the variable available to the image build as a
	// --build-arg (e.g. VITE_* or NEXT_PUBLIC_* values baked into a bundle).
	Build bool `json:"build"`
	Keep  bool `json:"keep,omitempty"`
}

const (
	maxEnvVars     = 200
	maxEnvValueLen = 32 << 10
)

var envKeyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// mergeEnv validates the variables a client sent and resolves Keep entries
// against the stored ones. The result replaces the app's whole env.
func mergeEnv(in []EnvVar, stored []EnvVar) ([]EnvVar, error) {
	if len(in) > maxEnvVars {
		return nil, ErrInvalid{fmt.Sprintf("at most %d environment variables are allowed", maxEnvVars)}
	}
	old := make(map[string]EnvVar, len(stored))
	for _, v := range stored {
		old[v.Key] = v
	}

	seen := make(map[string]bool, len(in))
	out := make([]EnvVar, 0, len(in))
	for _, v := range in {
		v.Key = strings.TrimSpace(v.Key)
		if v.Key == "" && v.Value == "" && !v.Keep {
			continue // blank row left in the form
		}
		if !envKeyRE.MatchString(v.Key) {
			return nil, ErrInvalid{fmt.Sprintf("environment variable name %q is invalid: use letters, digits and _, not starting with a digit", v.Key)}
		}
		if seen[v.Key] {
			return nil, ErrInvalid{fmt.Sprintf("environment variable %s is set twice", v.Key)}
		}
		seen[v.Key] = true

		if v.Keep {
			prev, ok := old[v.Key]
			if !ok {
				return nil, ErrInvalid{fmt.Sprintf("environment variable %s has no stored value to keep; enter a value", v.Key)}
			}
			v.Value = prev.Value
		}
		if len(v.Value) > maxEnvValueLen {
			return nil, ErrInvalid{fmt.Sprintf("environment variable %s is longer than %d bytes", v.Key, maxEnvValueLen)}
		}
		if strings.ContainsRune(v.Value, 0) {
			return nil, ErrInvalid{fmt.Sprintf("environment variable %s contains a NUL byte", v.Key)}
		}
		v.Keep = false
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// MaskSecrets returns env as the API shows it: secret values blanked.
func MaskSecrets(env []EnvVar) []EnvVar {
	out := make([]EnvVar, len(env))
	for i, v := range env {
		if v.Secret {
			v.Value = ""
		}
		out[i] = v
	}
	return out
}

// envList formats env for the container engine ("KEY=value").
func envList(env []EnvVar) []string {
	out := make([]string, len(env))
	for i, v := range env {
		out[i] = v.Key + "=" + v.Value
	}
	return out
}

// buildArgs returns the variables marked for the build.
func buildArgs(env []EnvVar) map[string]string {
	out := map[string]string{}
	for _, v := range env {
		if v.Build {
			out[v.Key] = v.Value
		}
	}
	return out
}

func envKeys(env []EnvVar) string {
	keys := make([]string, len(env))
	for i, v := range env {
		keys[i] = v.Key
	}
	return strings.Join(keys, ", ")
}

// ---- store ----

// Env returns an app's environment variables, secrets included, sorted by key.
func (s *Store) Env(app string) ([]EnvVar, error) {
	rows, err := s.db.Query(`SELECT key, value, secret, build FROM app_env WHERE app = ? ORDER BY key`, app)
	if err != nil {
		return nil, fmt.Errorf("load env of %s: %w", app, err)
	}
	defer rows.Close()

	var out []EnvVar
	for rows.Next() {
		var v EnvVar
		if err := rows.Scan(&v.Key, &v.Value, &v.Secret, &v.Build); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetEnv replaces all of an app's environment variables.
func (s *Store) SetEnv(app string, env []EnvVar) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM app_env WHERE app = ?`, app); err != nil {
		return fmt.Errorf("save env of %s: %w", app, err)
	}
	for _, v := range env {
		if _, err := tx.Exec(`INSERT INTO app_env (app, key, value, secret, build) VALUES (?, ?, ?, ?, ?)`,
			app, v.Key, v.Value, v.Secret, v.Build); err != nil {
			return fmt.Errorf("save env %s of %s: %w", v.Key, app, err)
		}
	}
	return tx.Commit()
}
