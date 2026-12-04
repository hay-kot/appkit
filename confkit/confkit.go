package confkit

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
)

// ErrHelp is returned by [Loader.Load] after it printed usage because the
// command line asked for -h or -help.
var ErrHelp = errors.New("confkit: help requested")

// Option configures a [Loader]. Layer options ([WithDefaults], [WithFunc],
// [WithFile], [WithEnv], [WithArgs], [WithMap], [WithFieldFunc]) run in the order
// they are passed, and a later layer wins over an earlier one for every value
// it sets. Other options can appear anywhere.
type Option interface {
	apply(s *settings) error
}

type optionFunc func(s *settings) error

func (f optionFunc) apply(s *settings) error { return f(s) }

type settings struct {
	layers      []layer
	description string
	output      io.Writer
	program     string
}

func (s *settings) add(l layer) error {
	s.layers = append(s.layers, l)
	return nil
}

// WithDescription sets the text after the program name in the NAME section
// of the help output.
func WithDescription(text string) Option {
	return optionFunc(func(s *settings) error {
		s.description = text
		return nil
	})
}

// layer is one source in the chain. collect reads the source without
// touching the config, so -help and the config-file path are known before
// any layer applies; apply then sets values in chain order.
type layer interface {
	sourceName() string
	collect(r *run) error
	apply(r *run) []error
}

// run holds the state of one Load call.
type run struct {
	tbl       *table
	root      reflect.Value
	cfgPtr    any
	pathArgs  map[string][]string // PathFlag name -> values from the command line
	envStages []*envLayer         // env layers in chain order, with their staged vars
}

// Loader fills a struct of type T from a chain of layers. Build one with
// [New]; it is not safe for concurrent use.
type Loader[T any] struct {
	s   settings
	tbl *table
	err error
}

// New returns a Loader for T. T must be a struct. Problems with T or the
// options, such as two fields that derive the same env name, are returned by
// [Loader.Load].
func New[T any](opts ...Option) *Loader[T] {
	l := &Loader[T]{s: settings{output: os.Stdout, program: filepath.Base(os.Args[0])}}
	var errs []error
	for _, o := range opts {
		if o != nil {
			errs = append(errs, o.apply(&l.s))
		}
	}
	t := reflect.TypeFor[T]()
	tbl, err := tableFor(t, "")
	errs = append(errs, err)
	if tbl != nil {
		l.tbl = tbl
		errs = append(errs, l.s.check(t, tbl))
	}
	l.err = errors.Join(errs...)
	return l
}

// Load runs every layer and returns the filled struct. All value errors from
// all layers are returned together, each naming the key and its source. If
// the command line asks for help, Load prints usage and returns [ErrHelp].
func (l *Loader[T]) Load() (T, error) {
	var cfg T
	if l.err != nil {
		return cfg, l.err
	}
	r := &run{tbl: l.tbl, root: reflect.ValueOf(&cfg).Elem(), cfgPtr: &cfg, pathArgs: map[string][]string{}}
	for _, ly := range l.s.layers {
		if err := ly.collect(r); err != nil {
			if errors.Is(err, ErrHelp) {
				l.Usage(l.s.output)
			}
			var zero T
			return zero, err
		}
	}
	var errs []error
	for _, ly := range l.s.layers {
		errs = append(errs, ly.apply(r)...)
	}
	if err := errors.Join(errs...); err != nil {
		var zero T
		return zero, err
	}
	return cfg, nil
}

// Load is shorthand for New[T](opts...).Load().
func Load[T any](opts ...Option) (T, error) {
	return New[T](opts...).Load()
}

func (s *settings) check(t reflect.Type, tbl *table) error {
	var errs []error
	var args, pathFiles int
	var argsL *argsLayer
	var pathFlags []string
	flags := map[string]bool{}
	for _, f := range tbl.fields {
		flags[f.flag], flags[f.short] = true, true
	}
	for _, ly := range s.layers {
		switch ly := ly.(type) {
		case *argsLayer:
			args++
			argsL = ly
		case *fileLayer:
			errs = append(errs, ly.bindTable(t, tbl))
			if ly.pathFlag != "" {
				pathFiles++
				pathFlags = append(pathFlags, ly.pathFlag)
				if flags[ly.pathFlag] {
					errs = append(errs, fmt.Errorf("confkit: PathFlag %q is also a field's flag", ly.pathFlag))
				}
			}
		case *envLayer:
			errs = append(errs, ly.checkNames(tbl))
		}
	}
	if args > 1 {
		errs = append(errs, errors.New("confkit: only one WithArgs layer is allowed"))
	}
	if argsL != nil {
		argsL.pathFlags = pathFlags
	}
	if pathFiles > 1 {
		errs = append(errs, errors.New("confkit: only one WithFile layer can have a PathFlag"))
	}
	return errors.Join(errs...)
}
