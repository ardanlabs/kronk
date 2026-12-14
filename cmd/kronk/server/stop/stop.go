// Package stop manages the server stop sub-command.
package stop

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"uuid"

	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/ardanlabs/kronk/cmd/kronk/server/internal/detached"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/spf13/cobra"
)

func runLocal(cmd *cobra.Command) error {
	base := defaults.BaseDir(client.GetBasePath(cmd))
	pidFile := pidFilePath(base)

	data, err := os.ReadFile(pidFile)
	if err != nil {
		return fmt.Errorf("read-file: %w", err)
	}

	number, token, _ := strings.Cut(strings.TrimSpace(string(data)), " ")
	pid, err := strconv.Atoi(number)
	if err != nil || pid <= 0 || strconv.Itoa(pid) != number {
		return errors.New("invalid detached server PID")
	}

	id, err := uuid.Parse(token)
	if err != nil || id == uuid.Nil() || id.String() != token {
		return fmt.Errorf("detached server identity mismatch: missing or invalid launch ID for PID %d; refusing to stop", pid)
	}

	if err := detached.Stop(cmd.Context(), base, pid, id); err != nil {
		return err
	}

	current, err := os.ReadFile(pidFile)
	if err != nil {
		return fmt.Errorf("recheck pid file: %w", err)
	}
	if !bytes.Equal(current, data) {
		return errors.New("pid file changed during shutdown; leaving it in place")
	}
	if err := os.Remove(pidFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove pid file: %w", err)
	}
	fmt.Printf("Kronk server accepted shutdown (PID: %d)\n", pid)

	return nil
}

func pidFilePath(basePath string) string {
	return filepath.Join(basePath, "kronk.pid")
}
