package app

import (
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sync"

	"github.com/vukiman1/udemy-studio/internal/adapter/ffmpeg"
	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

type CompressionOptions struct {
	FFmpeg  string
	FFprobe string
}

// newCompression returns nil when a tool is missing, so the page offers no button that could only fail.
func newCompression(options CompressionOptions, libraryDir string, media *os.Root, database *sql.DB, catalog *library.Catalog, startGate sync.Locker, logger *slog.Logger) *transcode.Service {
	required := []struct{ binary, hint string }{
		{options.FFmpeg, "install it or pass its path with --ffmpeg"},
		{options.FFprobe, "install it or pass its path with --ffprobe"},
		{ffmpeg.NiceBinary, "encodes run under it so they yield to the learner"},
	}
	for _, tool := range required {
		if _, err := exec.LookPath(tool.binary); err != nil {
			logger.Warn("compression disabled: "+tool.binary+" not found; "+tool.hint, "err", err)
			return nil
		}
	}
	tools := ffmpeg.Tools{FFmpeg: options.FFmpeg, FFprobe: options.FFprobe, LibraryDir: libraryDir}
	return transcode.NewService(transcode.Deps{
		Catalog: catalog,
		Prober:  tools,
		Encoder: tools,
		Files:   libraryFiles{media},
		Skips:   sqlite.NewCompressionSkipStore(database),
		Savings: sqlite.NewCompressionSavingStore(database),
		Leases:  sqlite.NewCompressionLeaseStore(database),
		History: sqlite.NewCompressionHistoryStore(database),
		Queue:   sqlite.NewCompressionQueueStore(database),
		// Machines helping with encoding use the same comparison and the same ffmpeg options as the server.
		Comparer:        tools,
		Machines:        sqlite.NewCompressionMachineStore(database),
		Staged:          sqlite.NewCompressionStagedStore(database),
		Events:          sqlite.NewCompressionEventStore(database),
		EncodeArguments: ffmpeg.EncodeArguments(),
		Logger:          logger,

		StartGate: startGate,
	})
}

// newFileMode is what os.Create gives a file, before the umask.
const newFileMode = 0o666

// libraryFiles is the library root, opening files as plain writers.
type libraryFiles struct{ *os.Root }

func (files libraryFiles) WriteFrom(path string, offset int64) (io.WriteCloser, error) {
	file, err := files.OpenFile(path, os.O_CREATE|os.O_WRONLY, newFileMode)
	if err != nil {
		return nil, err
	}
	if err := file.Truncate(offset); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}
