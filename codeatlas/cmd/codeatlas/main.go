package main

import (
	"fmt"
	"os"

	"github.com/mihajlo-jovanovic/codeatlas/internal/cli"
	"github.com/mihajlo-jovanovic/codeatlas/internal/serve"
)

const version = "0.0.0-phase8"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	switch cmd {
	case "--version", "version":
		fmt.Println(version)
	case "path":
		os.Exit(cli.RunPathFromArgs(args, os.Stdout, os.Stderr))
	case "neighbors":
		os.Exit(cli.RunNeighborsFromArgs(args, os.Stdout, os.Stderr))
	case "explain":
		os.Exit(cli.RunExplainFromArgs(args, os.Stdout, os.Stderr))
	case "query":
		os.Exit(cli.RunQueryFromArgs(args, os.Stdout, os.Stderr))
	case "update":
		os.Exit(cli.RunUpdateFromArgs(args, os.Stdout, os.Stderr))
	case "serve":
		os.Exit(runServe(args))
	case "--help", "-h", "help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "codeatlas: unknown command %q\n\n", cmd)
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "codeatlas — knowledge-graph query CLI")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintln(os.Stderr, `  codeatlas path "<src>" "<tgt>" [--graph PATH] [--max-hops N]`)
	fmt.Fprintln(os.Stderr, `  codeatlas neighbors "<label>" [--graph PATH] [--relation FILTER]`)
	fmt.Fprintln(os.Stderr, `  codeatlas explain "<label>" [--graph PATH]`)
	fmt.Fprintln(os.Stderr, `  codeatlas query "<question>" [--graph PATH] [--dfs] [--depth N] [--budget T]`)
	fmt.Fprintln(os.Stderr, "  codeatlas update [<path>] [--follow-symlinks]")
	fmt.Fprintln(os.Stderr, "  codeatlas serve [--graph PATH]")
	fmt.Fprintln(os.Stderr, "  codeatlas version")
}

// runServe parses serve-specific flags (`--graph`) and starts the MCP
// stdio server. Returns the process exit code.
func runServe(args []string) int {
	graphPath := cli.DefaultGraphPath
	for i := 0; i < len(args); i++ {
		if args[i] == "--graph" {
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "error: --graph requires a path argument")
				return 2
			}
			graphPath = args[i+1]
			i++
		}
	}
	if err := serve.Serve(graphPath); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	return 0
}
