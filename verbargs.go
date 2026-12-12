package main

import (
	"errors"
	"flag"
)

// parseIDAndFlags parses a verb whose one positional id may sit before or
// after its flags. It errors on a parse failure, a missing id or any extra
// positional.
func parseIDAndFlags(fs *flag.FlagSet, argv []string) (string, error) {
	var id string
	err := fs.Parse(argv)
	if err == nil && fs.NArg() > 0 { // the id may sit before the flags
		id = fs.Arg(0)
		err = fs.Parse(fs.Args()[1:])
	}
	if err == nil && (id == "" || fs.NArg() > 0) {
		err = errors.New("want exactly one id")
	}
	return id, err
}
