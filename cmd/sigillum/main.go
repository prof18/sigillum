// Command sigillum sends visual proof of agent UI work to Telegram or to the agent's chat.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/prof18/sigillum/internal/cli"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/paths"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "sigillum: %v\n", err)
		os.Exit(cli.ExitErr)
	}
	os.Exit(cli.Execute(cli.Deps{
		Paths:  paths.New(home, os.Getenv),
		Runner: execx.OS{},
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Stdin:  os.Stdin,
		Now:    time.Now,
		HTTP:   &http.Client{Timeout: 2 * time.Minute},
		Getenv: os.Getenv,
	}, os.Args[1:]))
}
