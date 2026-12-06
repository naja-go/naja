// Copyright 2026 The naja-go Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package naja

import (
	"errors"
	"strings"
	"testing"

	"github.com/naja-go/gpflag"
)

// A value from a binding satisfies a required flag, as one from the command
// line does.
func TestRequiredFlagSatisfiedByBinding(t *testing.T) {
	newCmd := func(config map[string]any) (*Command, *int) {
		cmd := &Command{Use: "app", Run: emptyRun}
		port := new(int)
		cmd.Flags().NewVar(port, "port", 0, "").
			BindEnv("NAJATEST_PORT").
			BindConfig(func(key string) any { return config[key] }, "port")
		if err := cmd.MarkFlagRequired("port"); err != nil {
			t.Fatal(err)
		}
		return cmd, port
	}

	t.Run("missing", func(t *testing.T) {
		cmd, _ := newCmd(nil)
		_, err := executeCommand(cmd)
		if err == nil || !strings.Contains(err.Error(), `required flag(s) "port" not set`) {
			t.Errorf("got %v, want a required flag error", err)
		}
	})
	t.Run("environment", func(t *testing.T) {
		t.Setenv("NAJATEST_PORT", "9000")
		cmd, port := newCmd(nil)
		if _, err := executeCommand(cmd); err != nil || *port != 9000 {
			t.Errorf("got port %d and error %v, want 9000", *port, err)
		}
	})
	t.Run("config", func(t *testing.T) {
		cmd, port := newCmd(map[string]any{"port": 9001})
		if _, err := executeCommand(cmd); err != nil || *port != 9001 {
			t.Errorf("got port %d and error %v, want 9001", *port, err)
		}
	})
	t.Run("command line", func(t *testing.T) {
		t.Setenv("NAJATEST_PORT", "9000")
		cmd, port := newCmd(nil)
		if _, err := executeCommand(cmd, "--port", "1"); err != nil || *port != 1 {
			t.Errorf("got port %d and error %v, want 1", *port, err)
		}
	})
}

// A flag with a value from a binding counts towards its flag groups.
func TestFlagGroupsCountBindings(t *testing.T) {
	newCmd := func() *Command {
		cmd := &Command{Use: "app", Run: emptyRun}
		cmd.Flags().New("json", false, "")
		cmd.Flags().Lookup("json").BindEnv("NAJATEST_JSON")
		cmd.Flags().New("yaml", false, "")
		cmd.Flags().New("user", "", "")
		cmd.Flags().Lookup("user").BindEnv("NAJATEST_USER")
		cmd.Flags().New("password", "", "")
		cmd.MarkFlagsMutuallyExclusive("json", "yaml")
		cmd.MarkFlagsRequiredTogether("user", "password")
		return cmd
	}

	t.Run("mutually exclusive", func(t *testing.T) {
		t.Setenv("NAJATEST_JSON", "true")
		if _, err := executeCommand(newCmd()); err != nil {
			t.Errorf("one flag of the group from the environment: %v", err)
		}
		_, err := executeCommand(newCmd(), "--yaml")
		if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
			t.Errorf("got %v, want a mutually exclusive error", err)
		}
	})
	t.Run("required together", func(t *testing.T) {
		t.Setenv("NAJATEST_USER", "ada")
		_, err := executeCommand(newCmd())
		if err == nil || !strings.Contains(err.Error(), "they must all be set") {
			t.Errorf("got %v, want a required together error", err)
		}
		if _, err := executeCommand(newCmd(), "--password", "x"); err != nil {
			t.Errorf("both flags of the group have a value: %v", err)
		}
	})
}

// LoadConfig is inherited by subcommands and called once, after the flags it
// may read and before any config binding.
func TestLoadConfig(t *testing.T) {
	tests := map[string]struct {
		args []string
		env  string
		want string
	}{
		"location from default":       {args: []string{"serve"}, want: "app.yaml"},
		"location from environment":   {args: []string{"serve"}, env: "env.yaml", want: "env.yaml"},
		"location from command line":  {args: []string{"serve", "--config", "cli.yaml"}, env: "env.yaml", want: "cli.yaml"},
		"location before the command": {args: []string{"--config", "cli.yaml", "serve"}, want: "cli.yaml"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if tt.env != "" {
				t.Setenv("NAJATEST_CONFIG", tt.env)
			}
			var (
				configFile, listen string
				config             map[string]any
				events             []string
			)
			root := &Command{Use: "app"}
			root.PersistentFlags().NewVar(&configFile, "config", "app.yaml", "").BindEnv("NAJATEST_CONFIG")
			root.LoadConfig = func(cmd *Command) error {
				events = append(events, "load "+configFile+" for "+cmd.Name())
				config = map[string]any{"listen": ":1"}
				return nil
			}

			serve := &Command{Use: "serve", Run: func(*Command, []string) {
				events = append(events, "run "+listen)
			}}
			listenFlag := serve.Flags().NewVar(&listen, "listen", ":8090", "").
				BindConfig(func(key string) any { return config[key] }, "listen")
			root.AddCommand(serve)

			if _, err := executeCommand(root, tt.args...); err != nil {
				t.Fatal(err)
			}
			if want := "load " + tt.want + " for serve, run :1"; strings.Join(events, ", ") != want {
				t.Errorf("got %q, want %q", strings.Join(events, ", "), want)
			}
			if listenFlag.Source() != gpflag.SourceConfig {
				t.Errorf("got source %v, want config", listenFlag.Source())
			}
		})
	}
}

// With TraverseChildren the flags of every parent are parsed on the way to
// the command, and the config is still loaded once.
func TestLoadConfigOnceWithTraverseChildren(t *testing.T) {
	loads := 0
	root := &Command{Use: "app", TraverseChildren: true}
	root.PersistentFlags().New("config", "app.yaml", "")
	root.LoadConfig = func(*Command) error { loads++; return nil }
	mid := &Command{Use: "mid"}
	leaf := &Command{Use: "leaf", Run: emptyRun}
	root.AddCommand(mid)
	mid.AddCommand(leaf)

	if _, err := executeCommand(root, "--config", "x.yaml", "mid", "leaf"); err != nil {
		t.Fatal(err)
	}
	if loads != 1 {
		t.Errorf("got %d loads, want 1", loads)
	}
}

// A config that fails to load is reported and nothing runs.
func TestLoadConfigError(t *testing.T) {
	cause := errors.New("no such file")
	ran := false
	root := &Command{Use: "app", Run: func(*Command, []string) { ran = true }}
	root.LoadConfig = func(*Command) error { return cause }

	_, err := executeCommand(root)
	if _, ok := errors.AsType[*gpflag.ConfigLoadError](err); !ok || !errors.Is(err, cause) {
		t.Errorf("got %v, want a ConfigLoadError that wraps the cause", err)
	}
	if ran {
		t.Error("the command ran after its config failed to load")
	}
}

// The config is not loaded for --help or --version, nor for shell completion.
func TestLoadConfigNotCalled(t *testing.T) {
	for name, args := range map[string][]string{
		"help":       {"--help"},
		"version":    {"--version"},
		"completion": {ShellCompNoDescRequestCmd, "--li"},
	} {
		t.Run(name, func(t *testing.T) {
			loads := 0
			root := &Command{Use: "app", Version: "1.0.0", Run: emptyRun}
			root.Flags().New("listen", ":8090", "")
			root.Flags().Lookup("listen").BindConfig(func(string) any { return nil }, "listen")
			root.LoadConfig = func(*Command) error { loads++; return errors.New("broken config") }

			if _, err := executeCommand(root, args...); err != nil {
				t.Fatal(err)
			}
			if loads != 0 {
				t.Errorf("got %d loads, want none", loads)
			}
		})
	}
}

// Help names the environment variables and config keys a flag is bound to.
func TestBindingsInHelp(t *testing.T) {
	root := &Command{Use: "app", Run: emptyRun}
	root.Flags().New("listen", ":8090", "address to listen on")
	root.Flags().Lookup("listen").BindEnv("APP_LISTEN").BindConfig(func(string) any { return nil }, "server.listen")

	output, err := executeCommand(root, "--help")
	if err != nil {
		t.Fatal(err)
	}
	if want := "(env APP_LISTEN, config server.listen)"; !strings.Contains(output, want) {
		t.Errorf("help does not contain %q:\n%s", want, output)
	}
}
