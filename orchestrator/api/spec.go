package api

import (
	_ "embed"
	"regexp"
	"strings"
)

// Spec is the OpenAPI contract this package is generated from.
//
//go:embed openapi.yaml
var Spec []byte

// Operation is one method on one path of the contract.
type Operation struct {
	Method, Path string
	Params       []string // the path's parameter names, in order
	// Public marks an operation with no security (security: []): signing
	// in, before there is a session.
	Public bool
}

var (
	specPath   = regexp.MustCompile(`^  (/[^ :]*):\s*$`)
	specMethod = regexp.MustCompile(`^    (get|post|put|patch|delete):\s*$`)
	specParam  = regexp.MustCompile(`\{([^}]+)\}`)
	specPublic = regexp.MustCompile(`^      security: \[\]\s*$`)
)

// Operations lists every operation in the contract. Tests use it to make
// sure no route is left out of a check that must cover them all.
func Operations() []Operation {
	var out []Operation
	path := ""
	for _, line := range strings.Split(string(Spec), "\n") {
		if strings.HasPrefix(line, "components:") {
			break
		}
		if m := specPath.FindStringSubmatch(line); m != nil {
			path = m[1]
			continue
		}
		if m := specMethod.FindStringSubmatch(line); m != nil && path != "" {
			op := Operation{Method: strings.ToUpper(m[1]), Path: path}
			for _, p := range specParam.FindAllStringSubmatch(path, -1) {
				op.Params = append(op.Params, p[1])
			}
			out = append(out, op)
			continue
		}
		if specPublic.MatchString(line) && len(out) > 0 {
			out[len(out)-1].Public = true
		}
	}
	return out
}
