package eval

import (
	"context"
	"errors"
	"io"
	"io/fs"

	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval/language"
)

type Bucket interface {
	// It should also implement slog.LogValuer for pretty printing in debug output
	// But it's not really necessary

	Reader(name string) (io.ReadCloser, error)
	Stat(name string) (fs.FileInfo, error)
	WriteFile(name string, r io.Reader, mode fs.FileMode) error
}

type Store interface {
	Reader(bucketType datastore.BucketType, name string) (io.ReadCloser, error)
	WriteFile(bucketType datastore.BucketType, name string, r io.Reader) error
}

type SaveFiler = func(r io.Reader) (string, error)

type Sandbox interface {
	// ReadFile reads contents of path from sandbox and pipes them to the given writer
	ReadFile(path string, w io.Writer) error
	// SaveFile reads contents of path from sandbox and saves them in the scratch
	SaveFile(path string, wf SaveFiler) (string, error)
	// WriteFile saves the io.Reader into that file in the box
	WriteFile(path string, r io.Reader, mode fs.FileMode) error

	FileExists(path string) bool

	GetID() int
	MemoryQuota() int64

	// if stdout == stderr, then it will act like exec.CombinedOutput()
	//
	// Once ctx is done it returns ctx's error and no statistics, unless the context
	// was cancelled with ErrRunOver.
	RunCommand(ctx context.Context, cmd []string, conf *RunConfig) (*RunStats, error)

	io.Closer
}

type BoxScheduler interface {
	RunBox2(ctx context.Context, req *Box2Request, memQuota int64) (*Box2Response, error)
	// RunMultibox2 is used for communication type problems.
	// It is used to run the manager's sandbox and the user's sandbox in parallel.
	// The response is returned for the manager sandbox.
	// The stats are returned for the user sandboxes.
	RunMultibox2(ctx context.Context, req *Multibox2Request, managerMemQuota int64, individualMemQuota int64) (*Box2Response, []*RunStats, error)

	Close(context.Context) error
}

// ErrRunOver is the cancellation cause for a process of a communication run that is
// stopped because its counterpart has finished. That is a normal end, not a cancelled
// run: its statistics (time, memory) still count.
var ErrRunOver = errors.New("the other side of the communication run has finished")

// IsRunOver reports whether ctx was cancelled with ErrRunOver.
func IsRunOver(ctx context.Context) bool { return errors.Is(context.Cause(ctx), ErrRunOver) }

type Box3Scheduler interface {
	RunBox3(ctx context.Context, req *Box3Request, memQuota int64) (*Box3Response, error)
	// RunMultibox3 is used for communication type problems.
	// It is used to run the manager's sandbox and the user's sandbox in parallel.
	// The response is returned for the manager sandbox.
	// The stats are returned for the user sandboxes.
	RunMultibox3(ctx context.Context, req *Multibox3Request, managerMemQuota int64, individualMemQuota int64) (*Box3Response, []*RunStats, error)

	Close(ctx context.Context) error
}

type LanguageManager interface {
	Language(name string) language.GraderLang
	Languages() map[string]language.GraderLang
	LanguageFromFilename(filename string) language.GraderLang
	LanguageVersions(ctx context.Context) map[string]string
}

type RunConfig struct {
	StderrToStdout bool

	InputPath string
	// If OutputPath or StderrPath are empty strings, they should default
	// to "/dev/null" for security reasons.
	OutputPath string
	StderrPath string

	MemoryLimit int

	// FileSizeLimit is the largest size, in kilobytes, of each file the program
	// writes, its output included. 0 means no limit.
	FileSizeLimit int

	TimeLimit     float64
	WallTimeLimit float64

	InheritEnv   bool
	EnvToInherit []string
	EnvToSet     map[string]string

	EnableInternet bool

	// AllowINode permits file locks (flock and the fcntl locks, leases and notifications).
	// Isolate-specific: they are blocked by default, because sandboxes that can open
	// the same file could use them to pass data to each other.
	AllowINode bool

	Directories []language.Directory
}

type RunStats struct {
	Memory int `json:"memory"`

	ExitCode   int  `json:"exit_code"`
	ExitSignal int  `json:"exit_signal"`
	Killed     bool `json:"killed"`

	Message string `json:"message"`
	Status  string `json:"status"`

	Time float64 `json:"time"`

	InternalMessage string `json:"internal_msg"`
	// WallTime float64 `json:"wall_time"`
	MemoryLimitExceeded bool `json:"memory_limit_exceeded"`
}
