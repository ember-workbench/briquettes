package harness

import (
	"errors"
	"io"
	"os"
	"time"
)

// observedStreams owns pipe readers and drain goroutines independently of
// os/exec's post-exit pipe timeout. The harness joins them before finalizing.
type observedStreams struct{ stdout, stderr *outputDrain }

type outputDrain struct {
	writer *os.File
	done   chan error
	stop   chan struct{}
	path   string
}

type stdoutMode uint8

const (
	pipeStdout stdoutMode = iota
	fileStdout
)

func newObservedStreams(request Request, mode stdoutMode) (*observedStreams, error) {
	open := newOutputDrain
	if mode == fileStdout {
		open = newFileOutputDrain
	}
	stdout, err := open(streamOutput{destination: request.Stdout, observer: request.Observer, stream: streamStdout})
	if err != nil {
		return nil, err
	}
	stderr, err := newOutputDrain(streamOutput{destination: request.Stderr, observer: request.Observer, stream: streamStderr})
	if err != nil {
		return nil, errors.Join(err, stdout.finish())
	}
	return &observedStreams{stdout: stdout, stderr: stderr}, nil
}

func newOutputDrain(destination io.Writer) (*outputDrain, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	drain := &outputDrain{writer: writer, done: make(chan error, 1)}
	go func() {
		_, err := io.Copy(destination, reader)
		drain.done <- errors.Join(err, reader.Close())
	}()
	return drain, nil
}

func (d *outputDrain) finish() error {
	err := d.writer.Close()
	if d.stop != nil {
		close(d.stop)
	}
	err = errors.Join(err, <-d.done)
	if d.path != "" {
		err = errors.Join(err, os.Remove(d.path))
	}
	return err
}

func (s *observedStreams) finish() error {
	return errors.Join(s.stdout.finish(), s.stderr.finish())
}

const (
	outputSpoolPattern = "factory-cli-output-"
	outputReadSize     = 16 << 10
	outputPollInterval = 10 * time.Millisecond
)

// A regular file prevents CLI runtimes from dropping pending nonblocking stdout
// writes at exit. Capture still tails in real time, using bounded memory, without
// making the producer wait on log persistence. The invocation owns and removes it.
func newFileOutputDrain(destination io.Writer) (*outputDrain, error) {
	writer, err := os.CreateTemp("", outputSpoolPattern)
	if err != nil {
		return nil, err
	}
	reader, err := os.Open(writer.Name())
	if err != nil {
		return nil, errors.Join(err, writer.Close(), os.Remove(writer.Name()))
	}
	drain := &outputDrain{writer: writer, done: make(chan error, 1), stop: make(chan struct{}), path: writer.Name()}
	go func() {
		err := drainFileOutput(reader, destination, drain.stop)
		drain.done <- errors.Join(err, reader.Close())
	}()
	return drain, nil
}

func drainFileOutput(reader io.Reader, destination io.Writer, stop <-chan struct{}) error {
	buffer := make([]byte, outputReadSize)
	ticker := time.NewTicker(outputPollInterval)
	defer ticker.Stop()
	for {
		n, err := reader.Read(buffer)
		if n > 0 {
			written, writeErr := destination.Write(buffer[:n])
			if writeErr != nil {
				return writeErr
			}
			if written != n {
				return io.ErrShortWrite
			}
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if n > 0 {
			continue
		}
		select {
		case <-stop:
			// The producer may have written since our preceding EOF check.
			_, err := io.Copy(destination, reader)
			return err
		case <-ticker.C:
		}
	}
}
