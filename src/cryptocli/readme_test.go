package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/shlex"
	"github.com/spf13/pflag"
)

func readme(t *testing.T) string {
	t.Helper()

	content, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

// Run generate_doc.sh when this fails.
func TestReadmeUsage(t *testing.T) {
	content := readme(t)

	if !strings.Contains(content, MODULELIST.Help()) {
		t.Error("the list of modules is out of date")
	}

	for name, info := range MODULELIST.modules {
		fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
		info.F().SetFlagSet(fs, nil)

		usage := fmt.Sprintf("```\nUsage of module %q:\n%s```\n", name, fs.FlagUsages())
		if !strings.Contains(content, usage) {
			t.Errorf("the usage of module %q is out of date", name)
		}
	}

	if got, want := strings.Count(content, "Usage of module"), len(MODULELIST.modules); got != want {
		t.Errorf("%d modules documented, want %d", got, want)
	}
}

// Parses the examples with the real parser. An unknown flag exits right away
// with the name of the module.
func TestReadmeExamples(t *testing.T) {
	defer func(args []string) { os.Args = args }(os.Args)

	command := regexp.MustCompile(`(?:^|\s)(?:\./)?cryptocli\s+(--.*)`)
	examples := 0

	for i, block := range strings.Split(readme(t), "```") {
		if i%2 == 0 {
			continue
		}

		block = strings.TrimSpace(strings.ReplaceAll(block, "\\\n", ""))
		match := command.FindStringSubmatch(block)
		// The parser exits on -h
		if match == nil || strings.Contains(block, " -h") {
			continue
		}
		examples++

		if strings.Contains(block, "\n") {
			t.Errorf("a line is missing its continuation in:\n%s", block)
			continue
		}

		args, err := shlex.Split(match[1])
		if err != nil {
			t.Errorf("%v in:\n%s", err, block)
			continue
		}

		os.Args = append([]string{"cryptocli"}, args...)
		if _, err := ParseFlags(); err != nil {
			t.Errorf("%v in:\n%s", err, block)
		}
	}

	if examples == 0 {
		t.Error("no example found")
	}
}
