package storeypole

import (
	"fmt"
	"go/token"
	"math/big"
	"strconv"

	"golang.org/x/tools/go/ssa"
)

type hostPrimitive struct {
	kind string
	cap  capabilitySet
}

func goHostPrimitive(call *ssa.CallCommon) hostPrimitive {
	if isHTTPBodyClose(call) {
		return hostPrimitive{kind: "reader_close"}
	}
	fn := call.StaticCallee()
	if fn == nil || fn.Pkg == nil {
		return hostPrimitive{}
	}
	switch fn.Pkg.Pkg.Path() {
	case "time":
		switch {
		case fn.Name() == "Now" && len(call.Args) == 0:
			return hostPrimitive{kind: "clock_now", cap: capClock}
		case fn.Name() == "Unix" && fn.Signature.Recv() != nil && len(call.Args) == 1:
			return hostPrimitive{kind: "clock_unix"}
		}
	case "math/rand/v2":
		if fn.Signature.Recv() == nil {
			switch fn.Name() {
			case "Int64":
				return hostPrimitive{kind: "random_int64", cap: capRandom}
			case "Int64N":
				return hostPrimitive{kind: "random_int64n", cap: capRandom}
			}
		}
	}
	return storagePrimitive(fn, call.Args)
}

func (l *lowering) freeValue(ty sort, bits int) term {
	value := term{code: "host" + strconv.Itoa(len(l.external)), sort: ty, bits: bits}
	l.external = append(l.external, value)
	return value
}

func (l *lowering) hostCall(host hostPrimitive, args []term, path string, pos token.Pos) ([]term, error) {
	switch host.kind {
	case "clock_now":
		value := l.freeValue(clockInstant, 0)
		l.environment = append(l.environment, bounded(value.code, 64))
		return []term{value}, nil
	case "clock_unix":
		if args[0].sort != clockInstant {
			return nil, fmt.Errorf("expected a modeled Go clock value")
		}
		return []term{{code: args[0].code, sort: integer, bits: 64}}, nil
	case "random_int64":
		value := l.freeValue(integer, 64)
		l.environment = append(l.environment, bounded(value.code, 64), app(">=", value.code, "0"))
		return []term{value}, nil
	case "random_int64n":
		if args[0].sort != integer {
			return nil, fmt.Errorf("expected a signed integer random bound")
		}
		bound := args[0].code
		positive := app(">", bound, "0")
		l.require(path, positive, pos, "RNG requires a positive random bound")
		value := l.freeValue(integer, 64)
		inRange := conjunction(app(">=", value.code, "0"), app("<", value.code, bound))
		l.environment = append(l.environment, implication(conjunction(path, positive), inRange))
		return []term{value}, nil
	}
	return l.hostResourceCall(host.kind, args, path, pos)
}

type concreteInstant struct {
	unix int64
}

func (h *virtualHost) call(primitive hostPrimitive, args []concreteValue) ([]concreteValue, error) {
	switch primitive.kind {
	case "clock_now":
		return []concreteValue{{data: concreteInstant{unix: h.clock.Unix()}}}, nil
	case "clock_unix":
		instant, ok := args[0].data.(concreteInstant)
		if !ok {
			return nil, fmt.Errorf("expected a modeled Go clock value")
		}
		return []concreteValue{concreteInt(instant.unix, 64)}, nil
	case "random_int64":
		return []concreteValue{concreteInt(h.random.Int64(), 64)}, nil
	case "random_int64n":
		bound, ok := args[0].data.(*big.Int)
		if !ok || !bound.IsInt64() || bound.Sign() <= 0 {
			return nil, fmt.Errorf("RNG requires a positive random bound")
		}
		return []concreteValue{concreteInt(h.random.Int64N(bound.Int64()), 64)}, nil
	}
	return h.resourceCall(primitive.kind, args)
}
