# Commander struct

A commander struct holds everything one command needs to run: its flag values,
anything derived from them, and its dependencies. The command's constructor
creates the struct, binds flags to its fields, and the hooks close over it.

Naja needs no special support for this. It is the recommended alternative to
package-level flag variables.

## The pattern

```go
// serveCommander holds everything the serve command needs to run.
type serveCommander struct {
	port int
	tags []string
	name string

	out io.Writer
}

func newServeCmd() *naja.Command {
	cmder := &serveCommander{}

	cmd := &naja.Command{
		Use:   "serve [name]",
		Short: "Run the server",
		Args:  naja.MaximumNArgs(1),
		PreRunE: func(cmd *naja.Command, args []string) error {
			if cmder.port == 0 {
				return errors.New("port must not be 0")
			}
			cmder.name = "default"
			if len(args) == 1 {
				cmder.name = args[0]
			}
			cmder.out = cmd.OutOrStdout()
			return nil
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd.Context())
		},
	}
	cmd.Flags().NewVarP(&cmder.port, "port", "p", 8080, "listen port")
	cmd.Flags().NewVar(&cmder.tags, "tag", nil, "tags (repeatable)")

	return cmd
}

func (c *serveCommander) run(ctx context.Context) error {
	fmt.Fprintf(c.out, "serving %q on :%d\n", c.name, c.port)
	return nil
}
```

Each part has one job:

- **The struct** is the command's typed options. Fields bound to flags hold
  the parsed values once the hooks run.
- **The constructor** creates a new struct on every call, so two command trees
  never share state.
- **`PreRunE`** finishes the struct: it validates values, fills in anything
  derived from flags, arguments, the environment or a config file, and takes
  what it needs from the command, such as its output stream.
- **`RunE`** only hands off to the `run` method.
- **`run`** does the work. It reads the struct and the context, and does not
  need the `*naja.Command`.

## Sharing a parent's options

Pass the parent's struct to the child's constructor. The child then reads the
parent's persistent flags as fields, not by flag name.

```go
type rootCommander struct {
	configDir string
}

func newRootCmd() *naja.Command {
	cmder := &rootCommander{}

	cmd := &naja.Command{Use: "app"}
	cmd.PersistentFlags().NewVar(&cmder.configDir, "config-dir", ".app", "config directory")

	cmd.AddCommand(newServeCmd(cmder))

	return cmd
}

type serveCommander struct {
	root *rootCommander
	// ...
}

func newServeCmd(root *rootCommander) *naja.Command {
	cmder := &serveCommander{root: root}
	// ...
}
```

Inside `serveCommander.run`, the parsed value is `c.root.configDir`.

## Testing

Build a new tree in each test, so no flag values carry over between tests:

```go
func TestServe(t *testing.T) {
	out := new(bytes.Buffer)
	cmd := newRootCmd()
	cmd.SetOut(out)
	cmd.SetArgs([]string{"serve", "-p", "9090", "api"})

	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "serving \"api\" on :9090\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
```

The `run` method can also be tested without Naja, by filling in the struct
directly:

```go
out := new(bytes.Buffer)
c := &serveCommander{port: 9090, name: "api", out: out}
err := c.run(context.Background())
```
