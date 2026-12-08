package cmd

import (
	"flag"
	"strings"
)

type boolFlag interface {
	flag.Value
	IsBoolFlag() bool
}

// parseFlagsInterspersed parses flags that may appear before or after
// positional arguments, stopping flag extraction at "--".
func parseFlagsInterspersed(fs *flag.FlagSet, args []string) error {
	var flagArgs []string
	var posArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if len(a) > 1 && a[0] == '-' {
			flagArgs = append(flagArgs, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if f := fs.Lookup(name); f != nil {
				if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) {
					flagArgs = append(flagArgs, args[i+1])
					i++
				}
			}
			continue
		}
		posArgs = append(posArgs, a)
	}
	ordered := make([]string, 0, len(flagArgs)+len(posArgs))
	ordered = append(ordered, flagArgs...)
	ordered = append(ordered, posArgs...)
	return fs.Parse(ordered)
}
