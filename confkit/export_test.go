package confkit

import "io"

// WithTestOutput sets where Load prints help and the program name it uses,
// so tests do not depend on os.Stdout or os.Args.
func WithTestOutput(w io.Writer, program string) Option {
	return optionFunc(func(s *settings) error {
		s.output, s.program = w, program
		return nil
	})
}
