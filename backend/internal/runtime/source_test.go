package runtime

import (
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"My_App":                "my-app",
		"ARZU-V/viman":          "arzu-v-viman",
		"  spaced  name ":       "spaced-name",
		"../../etc":             "etc",
		"a..b__c":               "a-b-c",
		"---":                   "",
		strings.Repeat("x", 80): strings.Repeat("x", 63),
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWithToken(t *testing.T) {
	got, err := withToken("https://github.com/o/r.git", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://x-access-token:tok@github.com/o/r.git" {
		t.Errorf("got %q", got)
	}
	if got, _ := withToken("https://github.com/o/r.git", ""); got != "https://github.com/o/r.git" {
		t.Errorf("empty token should leave URL unchanged, got %q", got)
	}
}

func TestReadBuildStreamSuccess(t *testing.T) {
	stream := `{"stream":"Step 1/2 : FROM nginx\n"}
{"stream":" ---> abc\nStep 2/2 : COPY . .\n"}
{"aux":{"ID":"sha256:1"}}
{"stream":"Successfully tagged app:latest\n"}`

	var lines []string
	if err := ReadBuildStream(strings.NewReader(stream), func(l string) { lines = append(lines, l) }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(lines) != 4 || lines[0] != "Step 1/2 : FROM nginx" {
		t.Errorf("lines = %q", lines)
	}
}

// The engine reports a failed build inside the stream, not as an HTTP error.
func TestReadBuildStreamFailure(t *testing.T) {
	stream := `{"stream":"Step 1/2 : RUN false\n"}
{"errorDetail":{"code":1,"message":"The command '/bin/sh -c false' returned a non-zero code: 1"},"error":"The command '/bin/sh -c false' returned a non-zero code: 1"}`

	err := ReadBuildStream(strings.NewReader(stream), nil)
	if err == nil || !strings.Contains(err.Error(), "non-zero code") {
		t.Fatalf("want build failure, got %v", err)
	}
}
