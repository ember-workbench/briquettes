package slug

import "testing"

func TestFactoryAcceptance(t *testing.T) {
	cases := map[string]string{
		"Hello World!": "hello-world", "Go___is---great": "go-is-great",
		"  many---spaces___here  ": "many-spaces-here", "": "", "!!!": "", "ABC123": "abc123",
	}
	for input, want := range cases {
		if got := Slugify(input); got != want {
			t.Errorf("Slugify(%q) = %q; want %q", input, got, want)
		}
	}
}
