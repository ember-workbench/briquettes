package harness

import (
	"errors"
	"io"
	"os"
)

// observedStreams owns pipe readers and drain goroutines independently of
// os/exec's post-exit pipe timeout. The harness joins them before finalizing.
type observedStreams struct{ stdout, stderr *outputDrain }

type outputDrain struct {
	writer *os.File
	done   chan error
}

func newObservedStreams(request Request) (*observedStreams, error) {
	stdout, err := newOutputDrain(streamOutput{destination: request.Stdout, observer: request.Observer, stream: streamStdout})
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
	return errors.Join(err, <-d.done)
}

func (s *observedStreams) finish() error {
	return errors.Join(s.stdout.finish(), s.stderr.finish())
}
