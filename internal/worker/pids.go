package worker

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
)

// PIDsPath is the local file where orka keeps the process group of each Run that it started.
// It is not in the Source: a pushed file must never tell orka which processes to signal.
const PIDsPath = ".orka/pids"

const maxPIDsFile = 1 << 20

// SavePIDs writes the process group of each Run to PIDsPath, at mode 0600.
func SavePIDs(projectFolder string, pids map[string]int) error {
	var content strings.Builder
	for _, id := range slices.Sorted(maps.Keys(pids)) {
		content.WriteString(id + " " + strconv.Itoa(pids[id]) + "\n")
	}
	if err := safefile.MakeFolders(projectFolder, path.Dir(PIDsPath)); err != nil {
		return fmt.Errorf("%s: %w", PIDsPath, err)
	}
	if err := safefile.WriteAtomic(projectFolder, PIDsPath, []byte(content.String()), 0o600, safefile.Stamp{}); err != nil {
		return fmt.Errorf("%s: %w", PIDsPath, err)
	}
	return nil
}

// LoadPIDs reads PIDsPath. It skips a line that does not hold a Run ID and a PID that a process group can have,
// so a broken line can never become a signal to every process of the user.
func LoadPIDs(projectFolder string) (map[string]int, error) {
	content, err := safefile.ReadRegular(projectFolder, PIDsPath, maxPIDsFile)
	if errors.Is(err, safefile.ErrNotFound) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", PIDsPath, err)
	}
	pids := map[string]int{}
	for _, line := range strings.Split(string(content), "\n") {
		id, pidText, found := strings.Cut(line, " ")
		if !found {
			continue
		}
		pid, err := strconv.Atoi(pidText)
		if _, _, _, idErr := run.ParseID(id); idErr != nil || err != nil || !validPID(pid) {
			continue
		}
		pids[id] = pid
	}
	return pids, nil
}

// validPID reports whether pid can be a process group that orka started. kill(2) takes only 32 bits,
// so a larger number could wrap to -1, which means every process of the user.
func validPID(pid int) bool {
	return pid >= 2 && pid <= math.MaxInt32
}
