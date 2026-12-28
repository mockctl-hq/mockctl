package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mockctl-hq/mockctl/internal/app"
	"github.com/mockctl-hq/mockctl/internal/tui"
	"github.com/mockctl-hq/mockctl/internal/tui/types"
	"github.com/spf13/cobra"
)

var studioCmd = &cobra.Command{
	Use:   "studio",
	Short: "Start the Terminal UI (Studio)",
	RunE: func(cmd *cobra.Command, args []string) error {
		// PKS-008 & PKS-028: Configure slog to write to ~/.mockctl/daemon.log ONLY.
		// Writing logs to stdout will corrupt the TUI.
		userHome, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("failed to get user home dir: %w", err)
		}
		logDir := filepath.Join(userHome, ".mockctl")
		_ = os.MkdirAll(logDir, 0750)
		logPath := filepath.Join(logDir, "daemon.log")
		logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600) // #nosec G304 -- user-selected log file path
		if err != nil {
			return fmt.Errorf("failed to open daemon.log: %w", err)
		}
		defer func() { _ = logFile.Close() }()

		logger := slog.New(slog.NewJSONHandler(logFile, nil))
		slog.SetDefault(logger)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		// Intercept OS signals for graceful shutdown
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-sigChan
			cancel()
		}()

		// Boot Backend Application Core
		coreApp, err := app.NewApp(ctx)
		if err != nil {
			return fmt.Errorf("failed to initialize backend: %w", err)
		}

		// Read CLI flag for port
		port, _ := cmd.Flags().GetInt("port")

		// Start Daemon in Background
		serverErrChan := coreApp.ServeInBackground(ctx, port)
		go func() {
			if err := <-serverErrChan; err != nil {
				logger.Error("Background server crashed", "error", err)
			}
		}()

		// Load persisted settings from BBolt system.db, or fall back to defaults
		settingsCfg := types.DefaultSettingsConfig()
		if savedBytes, err := coreApp.LoadSettingsConfig(ctx); err == nil && len(savedBytes) > 0 {
			if loadedCfg, err := types.DeserializeSettingsConfig(savedBytes); err == nil {
				settingsCfg = loadedCfg
			}
		}

		// Create Global Context with loaded settings config
		tuiCtx := types.TUIContext{
			Ctx:        ctx,
			Core:       coreApp,
			ActivePort: port, // We will dynamically read this from SystemStore later
			Settings:   settingsCfg,
		}

		// Initialize Theming (checks NO_COLOR and terminal background)
		if tuiCtx.Settings != nil {
			types.ApplyTheme(tuiCtx.Settings.ActiveTheme)
		} else {
			types.InitTheme()
		}

		// Launch BubbleTea Program
		// PKS-008: Must use AltScreen and MouseCellMotion
		p := tea.NewProgram(tui.NewRootModel(tuiCtx), tea.WithAltScreen(), tea.WithMouseCellMotion())
		if _, err := p.Run(); err != nil {
			return err
		}

		fmt.Println("Mock:ctl Studio closed gracefully.")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(studioCmd)
	studioCmd.Flags().Int("port", 8080, "Port to run the mock server on")
}
