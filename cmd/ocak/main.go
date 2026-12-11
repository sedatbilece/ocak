// Command ocak is a terminal coding agent for local (Ollama) and cloud (OpenRouter) models.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/provider"
	"github.com/sedatbilece/ocak/internal/provider/fake"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
	"github.com/sedatbilece/ocak/internal/provider/openrouter"
	"github.com/sedatbilece/ocak/internal/secret"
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
	// Cancelling ctx stops background work such as the nvidia-smi watcher.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	keyPath := secret.Path(*configPath)
	key, keySource, keyErr := cloudKey(keyPath)
	if keyErr != nil {
		if notice != "" {
			notice += "\n"
		}
		notice += "the saved OpenRouter key could not be read: " + keyErr.Error() + " — enter it again with /key"
	}
	m := tui.New(tui.Options{
		Config:     cfg,
		Providers:  selectProviders(cfg, key),
		ConfigPath: *configPath,
		KeyPath:    keyPath,
		KeySource:  keySource,
		Version:    version,
		Workdir:    wd,
		Notice:     notice,
		Monitor:    true,
		Context:    ctx,
	})
	// Mouse capture lets the wheel scroll the conversation; text is then
	// selected with Shift+drag (Windows Terminal and most others).
	popts := []tea.ProgramOption{tea.WithAltScreen()}
	if cfg.UI.Mouse {
		popts = append(popts, tea.WithMouseCellMotion())
	}
	final, err := tea.NewProgram(m, popts...).Run()
	// Background bash jobs end with ocak (bubbletea returns here after a
	// panic too). Only a killed ocak process can leave them behind.
	if fm, ok := final.(tui.Model); ok {
		fm.Close()
		// The alternate screen is gone; print the conversation so it stays
		// in the terminal's scrollback.
		if t := fm.Transcript(); t != "" && err == nil {
			fmt.Println(t)
		}
	} else {
		m.Close()
	}
	return err
}

// cloudKey finds the OpenRouter key: OPENROUTER_API_KEY first, then the
// DPAPI-encrypted file saved with /key. source is "env", "saved" or "".
func cloudKey(keyPath string) (key, source string, err error) {
	if k := os.Getenv(openrouter.KeyEnv); k != "" {
		return k, "env", nil
	}
	k, err := secret.Load(keyPath)
	if err != nil || k == "" {
		return "", "", err
	}
	return k, "saved", nil
}

// selectProviders picks the backend for each side. general.provider = "fake"
// forces the demo provider everywhere. The OpenRouter key is never stored in
// the config.
func selectProviders(cfg config.Config, cloudKey string) map[config.Side]provider.Provider {
	if cfg.General.Provider == "fake" {
		f := fake.New()
		return map[config.Side]provider.Provider{config.SideLocal: f, config.SideCloud: f}
	}
	return map[config.Side]provider.Provider{
		config.SideLocal: ollama.New(cfg.Local.Host, cfg.Local.Model),
		config.SideCloud: openrouter.New(openrouter.Options{
			Key: cloudKey, Model: cfg.Cloud.Model, CacheDir: openrouter.DefaultCacheDir(),
		}),
	}
}
