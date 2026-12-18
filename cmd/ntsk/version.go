package main

import (
	"bytes"
	"fmt"
	"io"
	"runtime"

	"github.com/nostreka/tasks/internal/version"

	"github.com/nostreka/tasks"
	"github.com/spf13/cobra"
)

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "print version information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return writeVersion(cmd.OutOrStdout(), currentOutputMode())
		},
	}
}

// writeVersion renders the build identity for the given output mode. It backs
// both `ntsk version` and the conventional root `--version` flag so the two
// spellings can never drift.
func writeVersion(out io.Writer, mode outputMode) error {
	switch mode {
	case outputAgent:
		_, err := fmt.Fprintf(out, "OK version version=%s agent_format=%d\n",
			agentValue(version.Version), agentFormatVersion)
		return err
	case outputJSON:
		var buf bytes.Buffer
		payload := map[string]any{
			"name":         "ntsk",
			"version":      version.Version,
			"commit":       version.Commit,
			"built":        version.BuildDate,
			"distribution": version.Distribution,
			"go":           runtime.Version(),
			"os":           runtime.GOOS,
			"arch":         runtime.GOARCH,
			"agent_format": agentFormatVersion,
		}
		if err := emitJSON(&buf, payload); err != nil {
			return err
		}
		_, err := fmt.Fprint(out, buf.String())
		return err
	}
	_, err := fmt.Fprintf(out,
		"ntsk %s\n"+
			"  commit:  %s\n"+
			"  built:   %s\n"+
			"  go:      %s\n"+
			"  os/arch: %s/%s\n",
		version.Version, version.Commit, version.BuildDate,
		runtime.Version(), runtime.GOOS, runtime.GOARCH,
	)
	return err
}

func newLicenseCmd() *cobra.Command {
	return &cobra.Command{
		Use: "license", Short: "print attribution and the MIT license", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), tasks.License())
			return err
		},
	}
}
