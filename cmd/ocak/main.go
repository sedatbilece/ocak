// Command ocak is a terminal coding agent for local (Ollama) and cloud (OpenRouter) models.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
	"github.com/sedatbilece/ocak/internal/tui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ocak:", err)
		os.Exit(1)
	}
}

func run() error {
	defaultPath, err := config.DefaultPath()
	if err != nil {
		return err
	}
	var (
		configPath  = flag.String("config", defaultPath, "path to config.toml")
		showVersion = flag.Bool("version", false, "print version and exit")
		initConfig  = flag.Bool("init-config", false, "write the default config file if it does not exist, then exit")
		side        = flag.String("side", "", "override side: local or cloud")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println("ocak", version)
		return nil
	}

	cfg, exists, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	if *initConfig {
		if exists {
			fmt.Println("config already exists:", *configPath)
			return nil
		}
		if err := config.Save(*configPath, cfg); err != nil {
			return err
		}
		fmt.Println("wrote default config:", *configPath)
		return nil
	}

	if *side != "" {
		cfg.General.Side = config.Side(*side)
		if err := cfg.Validate(); err != nil {
			return err
		}
	}

	notice := ""
	if !exists {
		notice = "No config file found; using defaults. Run `ocak -init-config` to create " + *configPath
	}

	wd, _ := os.Getwd()
	m := tui.New(tui.Options{
		Config:   cfg,
		Provider: selectProvider(cfg),
		Version:  version,
		Workdir:  wd,
		Notice:   notice,
	})
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

// selectProvider picks the backend. Stage 0 only has the fake provider; the
// Ollama and OpenRouter providers arrive in stages 1 and 6.
func selectProvider(cfg config.Config) provider.Provider {
	_ = cfg
	return fake.New()
}
