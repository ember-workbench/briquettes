package harness

import _ "embed"

//go:embed fixtures/mock-session.jsonl
var mockSessionOutput []byte

func runObservedMock(request Request, respond func(Request) (string, error)) (string, error) {
	response, err := respond(request)
	_, _ = (streamOutput{destination: request.Stdout, observer: request.Observer, stream: streamStdout}).Write(mockSessionOutput)
	if request.Observer != nil {
		code := 0
		if err != nil {
			code = 1
		}
		request.Observer.ProcessExited(&code, err)
	}
	return response, err
}
