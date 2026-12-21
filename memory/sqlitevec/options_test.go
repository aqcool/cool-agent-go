package sqlitevec

import "testing"

func TestWithDisableAutoMemoryOnExternalContext(t *testing.T) {
	opts := defaultOptions.clone()
	if opts.disableAutoMemoryOnExternalContext {
		t.Fatal("disable auto memory on external context should default to false")
	}

	WithDisableAutoMemoryOnExternalContext(true)(&opts)
	if !opts.disableAutoMemoryOnExternalContext {
		t.Fatal("disable auto memory on external context should be true")
	}

	WithDisableAutoMemoryOnExternalContext(false)(&opts)
	if opts.disableAutoMemoryOnExternalContext {
		t.Fatal("disable auto memory on external context should be false")
	}
}
