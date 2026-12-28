package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/mockctl-hq/mockctl/internal/app"
	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func terminalWidth() int {
	width, _, err := term.GetSize(os.Stdout.Fd())
	if err != nil || width <= 0 {
		return 80
	}
	return width
}

func formatBannerString(opts app.ServeOptions, port int, endpoints []project.EndpointHandler, width int) string {
	if opts.Quiet {
		if opts.Port == 0 {
			return fmt.Sprintf("http://%s:%d\n", opts.Host, port)
		}
		return ""
	}
	if width <= 0 {
		width = 80
	}

	watchStatus := "OFF"
	if opts.Watch {
		watchStatus = "ON"
	}
	corsStatus := "ON"
	if opts.NoCORS {
		corsStatus = "OFF"
	}
	specDisplay := opts.SpecPath
	if specDisplay == "" {
		specDisplay = "(auto-discovered)"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "🚀 Mock:ctl Headless Server v%s\n", Version)
	if opts.SocketPath != "" {
		fmt.Fprintf(&b, "📍 Socket:  unix://%s\n", opts.SocketPath)
	} else {
		fmt.Fprintf(&b, "📍 Local:   http://%s:%d\n", opts.Host, port)
	}
	if opts.Docs {
		fmt.Fprintf(&b, "📚 Docs:    http://%s:%d/__mockctl/docs\n", opts.Host, port)
	}
	if lanIP := getOutboundIP(); lanIP != "" && lanIP != "127.0.0.1" && lanIP != opts.Host {
		fmt.Fprintf(&b, "🌐 Network: http://%s:%d\n", lanIP, port)
	}
	fmt.Fprintf(&b, "📄 Spec:    %s (Watch: %s | CORS: %s)\n", specDisplay, watchStatus, corsStatus)
	if opts.DelayMs > 0 || opts.ErrorRate > 0 {
		fmt.Fprintf(&b, "⚡ Chaos:   Delay: %dms | Error: %d%%\n", opts.DelayMs, opts.ErrorRate)
	}

	divLen := width
	if divLen > 50 {
		divLen = 50
	}
	b.WriteString(strings.Repeat("─", divLen) + "\n")
	b.WriteString("Available Endpoints:\n")
	maxDisplay := 6
	if opts.Verbose || len(endpoints) <= maxDisplay {
		for _, ep := range endpoints {
			fmt.Fprintf(&b, "  %-7s %s\n", ep.Method, ep.Path)
		}
	} else {
		for i := 0; i < maxDisplay; i++ {
			fmt.Fprintf(&b, "  %-7s %s\n", endpoints[i].Method, endpoints[i].Path) // #nosec G602 -- i < maxDisplay <= len(endpoints)
		}
		fmt.Fprintf(&b, "  ... and %d more endpoints (-v to view all)\n", len(endpoints)-maxDisplay)
	}
	b.WriteString("Ready. [r: reload | v: verbose | d: dump | s: reset | t: routes | c: clear | q: quit]")

	content := b.String()
	noColor := os.Getenv("NO_COLOR") != ""
	if width >= 70 {
		boxWidth := width - 4
		if boxWidth > 86 {
			boxWidth = 86
		}
		style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).Width(boxWidth)
		if !noColor {
			style = style.BorderForeground(lipgloss.Color("63"))
		}
		content = style.Render(content)
	} else if !noColor {
		content = lipgloss.NewStyle().PaddingLeft(0).Render(content)
	}
	return "\n" + content + "\n\n"
}

func formatRoutesTable(endpoints []project.EndpointHandler) string {
	var b strings.Builder
	b.WriteString("┌──────────────────────────── Registered Routes ────────────────────────────┐\r\n")
	b.WriteString("│ METHOD   PATH                                     OPERATION ID            │\r\n")
	for _, ep := range endpoints {
		opID := ep.OperationID
		if opID == "" {
			opID = "-"
		}
		fmt.Fprintf(&b, "│ %-8s %-40s %-23s │\r\n", shared.SanitizeANSI(ep.Method), shared.SanitizeANSI(ep.Path), shared.SanitizeANSI(opID))
	}
	fmt.Fprintf(&b, "│ %-8s %-40s %-23s │\r\n", "GET", "/__mockctl/health", "mockctlHealth")
	b.WriteString("└───────────────────────────────────────────────────────────────────────────┘\r\n")
	return b.String()
}

func printBanner(opts app.ServeOptions, port int, endpoints []project.EndpointHandler) {
	if out := formatBannerString(opts, port, endpoints, terminalWidth()); out != "" {
		fmt.Print(out)
	}
}

func getOutboundIP() string {
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer func() { _ = conn.Close() }()
	localAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || localAddr == nil {
		return ""
	}
	return localAddr.IP.String()
}
