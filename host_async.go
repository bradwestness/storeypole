package storeypole

import (
	"fmt"
	"go/token"
	"go/types"
	"math/big"
	"time"

	"golang.org/x/tools/go/ssa"
)

type concreteContext struct {
	parent      *concreteContext
	canceled    bool
	hasDeadline bool
	deadline    time.Time
}

func (c *concreteContext) isDone(now time.Time) bool {
	if c == nil {
		return false
	}
	if c.canceled {
		return true
	}
	if c.hasDeadline && !now.Before(c.deadline) {
		return true
	}
	return c.parent.isDone(now)
}

type concreteCancel struct {
	ctx *concreteContext
}

type concreteWaitGroup struct {
	count int64
}

func isContextType(ty types.Type) bool {
	named, ok := types.Unalias(ty).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "context" && named.Obj().Name() == "Context"
}

func isCancelFuncType(ty types.Type) bool {
	named, ok := types.Unalias(ty).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "context" && named.Obj().Name() == "CancelFunc"
}

func isWaitGroupPointer(ty types.Type) bool {
	return isNamedPointer(ty, "sync", "WaitGroup")
}

func isCancelFuncCall(call *ssa.CallCommon) bool {
	return !call.IsInvoke() && call.StaticCallee() == nil && call.Value != nil && isCancelFuncType(call.Value.Type())
}

func asyncHostPrimitive(call *ssa.CallCommon) hostPrimitive {
	if isCancelFuncCall(call) {
		return hostPrimitive{kind: "async_cancel", cap: capAsync}
	}
	if call.IsInvoke() && isContextType(call.Value.Type()) && call.Method.Name() == "Err" {
		return hostPrimitive{kind: "async_ctx_err", cap: capAsync}
	}
	fn := call.StaticCallee()
	if fn == nil || fn.Pkg == nil {
		return hostPrimitive{}
	}
	switch fn.Pkg.Pkg.Path() {
	case "context":
		if fn.Signature.Recv() != nil {
			return hostPrimitive{}
		}
		return contextPrimitive(fn.Name())
	case "sync":
		if hasReceiver(fn, "sync", "WaitGroup") {
			return waitGroupPrimitive(fn.Name())
		}
	case "time":
		if fn.Signature.Recv() == nil && fn.Name() == "Unix" {
			return hostPrimitive{kind: "clock_unix_time"}
		}
	}
	return hostPrimitive{}
}

func contextPrimitive(name string) hostPrimitive {
	switch name {
	case "Background", "TODO":
		return hostPrimitive{kind: "async_ctx_bg", cap: capAsync}
	case "WithCancel":
		return hostPrimitive{kind: "async_ctx_cancel", cap: capAsync}
	case "WithTimeout":
		return hostPrimitive{kind: "async_ctx_timeout", cap: capAsync | capClock}
	case "WithDeadline":
		return hostPrimitive{kind: "async_ctx_deadline", cap: capAsync | capClock}
	default:
		return hostPrimitive{}
	}
}

func waitGroupPrimitive(name string) hostPrimitive {
	switch name {
	case "Add":
		return hostPrimitive{kind: "async_wg_add", cap: capAsync}
	case "Done":
		return hostPrimitive{kind: "async_wg_done", cap: capAsync}
	case "Wait":
		return hostPrimitive{kind: "async_wg_wait", cap: capAsync}
	case "Go":
		return hostPrimitive{kind: "async_wg_go", cap: capAsync}
	default:
		return hostPrimitive{}
	}
}

func (l *lowering) symbolicAsync(f frame, node *ssa.Call, op string, args []term, path string) ([]term, error) {
	switch op {
	case "async_ctx_bg":
		return []term{{code: "true", sort: asyncContextHandle}}, nil
	case "async_ctx_cancel", "async_ctx_timeout", "async_ctx_deadline":
		return l.symbolicContextDerive(f, node, op, args)
	case "async_cancel":
		if args[0].sort != asyncCancelHandle {
			return nil, fmt.Errorf("expected a modeled context.CancelFunc")
		}
		if args[0].address != nil {
			f.memory[args[0].address.allocation] = term{code: "true", sort: failure}
		}
		return nil, nil
	case "async_ctx_err":
		return l.symbolicContextErr(f, args[0])
	case "async_wg_add", "async_wg_done", "async_wg_wait":
		return l.symbolicWaitGroup(f, op, args, path, node.Pos())
	default:
		return nil, fmt.Errorf("unmodeled async primitive %q", op)
	}
}

func (l *lowering) symbolicContextDerive(f frame, node *ssa.Call, op string, args []term) ([]term, error) {
	if args[0].sort != asyncContextHandle {
		return nil, fmt.Errorf("expected a modeled context.Context parent")
	}
	state := term{code: "false", sort: failure}
	if args[0].address != nil {
		if inherited, ok := f.memory[args[0].address.allocation]; ok {
			state = inherited
		}
	}
	if op == "async_ctx_timeout" || op == "async_ctx_deadline" {
		expired := l.freeValue(failure, 0)
		state = term{code: disjunction(state.code, expired.code), sort: failure}
	}
	f.memory[node] = state
	addr := &localRecordAddress{allocation: node}
	return []term{
		{code: "true", sort: asyncContextHandle, address: addr},
		{code: "true", sort: asyncCancelHandle, address: addr},
	}, nil
}

func (l *lowering) symbolicContextErr(f frame, ctxTerm term) ([]term, error) {
	if ctxTerm.sort != asyncContextHandle {
		return nil, fmt.Errorf("expected a modeled context.Context")
	}
	if ctxTerm.address == nil {
		return []term{{code: "false", sort: failure, nil: true}}, nil
	}
	state, ok := f.memory[ctxTerm.address.allocation]
	if !ok {
		return []term{l.freeValue(failure, 0)}, nil
	}
	return []term{state}, nil
}

func (l *lowering) symbolicWaitGroup(f frame, op string, args []term, path string, pos token.Pos) ([]term, error) {
	if args[0].sort != waitGroupHandle || args[0].address == nil {
		return nil, fmt.Errorf("expected a modeled sync.WaitGroup")
	}
	cur, ok := f.memory[args[0].address.allocation]
	if !ok {
		return nil, fmt.Errorf("WaitGroup is outside the current frame")
	}
	switch op {
	case "async_wg_add":
		if args[1].sort != integer {
			return nil, fmt.Errorf("WaitGroup.Add requires an integer delta")
		}
		next := l.define(term{code: app("+", cur.code, args[1].code), sort: integer})
		l.require(path, app(">=", next.code, "0"), pos, "WaitGroup counter must not become negative")
		f.memory[args[0].address.allocation] = next
	case "async_wg_done":
		next := l.define(term{code: app("-", cur.code, "1"), sort: integer})
		l.require(path, app(">=", next.code, "0"), pos, "WaitGroup counter must not become negative")
		f.memory[args[0].address.allocation] = next
	case "async_wg_wait":
		l.require(path, app("=", cur.code, "0"), pos, "WaitGroup counter must reach zero before Wait")
	}
	return nil, nil
}

func (l *lowering) symbolicWaitGroupGo(f frame, node *ssa.Call, path string) ([]term, error) {
	call := node.Common()
	if len(call.Args) != 2 {
		return nil, fmt.Errorf("WaitGroup.Go requires a WaitGroup receiver and function argument")
	}
	wg, err := f.value(call.Args[0])
	if err != nil || wg.sort != waitGroupHandle {
		return nil, fmt.Errorf("WaitGroup.Go requires a modeled sync.WaitGroup")
	}
	taskFn, ok := call.Args[1].(*ssa.Function)
	if !ok || len(taskFn.Params) != 0 || len(taskFn.FreeVars) != 0 || len(taskFn.Blocks) == 0 {
		return nil, fmt.Errorf("WaitGroup.Go models only static zero-argument package functions")
	}
	returns, err := l.function(taskFn, nil, path, f.memory)
	if err != nil {
		return nil, err
	}
	if len(returns) > 0 {
		l.mergeMemory(f.memory, returns)
	}
	paths := make([]string, 0, len(returns))
	for _, out := range returns {
		paths = append(paths, out.path)
	}
	l.require(path, disjunction(paths...), node.Pos(), "WaitGroup.Go task must return on every reachable path")
	return nil, nil
}

func (h *virtualHost) asyncCall(op string, args []concreteValue) ([]concreteValue, error) {
	switch op {
	case "async_ctx_bg":
		return []concreteValue{{data: &concreteContext{}}}, nil
	case "async_ctx_cancel", "async_ctx_timeout", "async_ctx_deadline":
		return h.asyncDeriveContext(op, args)
	case "async_cancel":
		cancel, ok := args[0].data.(concreteCancel)
		if !ok || cancel.ctx == nil {
			return nil, fmt.Errorf("expected a modeled context.CancelFunc")
		}
		cancel.ctx.canceled = true
		return nil, nil
	case "async_ctx_err":
		ctx, ok := args[0].data.(*concreteContext)
		if !ok {
			return nil, fmt.Errorf("expected a modeled context.Context")
		}
		if ctx.isDone(h.clock) {
			return []concreteValue{{data: concreteError("context canceled or deadline exceeded")}}, nil
		}
		return []concreteValue{{}}, nil
	case "async_wg_add", "async_wg_done", "async_wg_wait":
		return asyncWaitGroupCall(op, args)
	default:
		return nil, fmt.Errorf("unmodeled async primitive %q", op)
	}
}

func (h *virtualHost) asyncDeriveContext(op string, args []concreteValue) ([]concreteValue, error) {
	parent, ok := args[0].data.(*concreteContext)
	if !ok {
		return nil, fmt.Errorf("expected a modeled context.Context parent")
	}
	child := &concreteContext{parent: parent}
	switch op {
	case "async_ctx_timeout":
		dur, ok := args[1].data.(*big.Int)
		if !ok || !dur.IsInt64() {
			return nil, fmt.Errorf("context.WithTimeout expects a duration")
		}
		child.hasDeadline = true
		child.deadline = h.clock.Add(time.Duration(dur.Int64()))
	case "async_ctx_deadline":
		inst, ok := args[1].data.(concreteInstant)
		if !ok {
			return nil, fmt.Errorf("context.WithDeadline expects a modeled time.Time")
		}
		child.hasDeadline = true
		child.deadline = inst.instant
	}
	return []concreteValue{{data: child}, {data: concreteCancel{ctx: child}}}, nil
}

func asyncWaitGroupCall(op string, args []concreteValue) ([]concreteValue, error) {
	wg, ok := args[0].data.(*concreteWaitGroup)
	if !ok {
		return nil, fmt.Errorf("expected a modeled sync.WaitGroup")
	}
	switch op {
	case "async_wg_add":
		delta, ok := args[1].data.(*big.Int)
		if !ok || !delta.IsInt64() {
			return nil, fmt.Errorf("WaitGroup.Add expects an integer delta")
		}
		wg.count += delta.Int64()
		if wg.count < 0 {
			return nil, fmt.Errorf("sync: negative WaitGroup counter")
		}
	case "async_wg_done":
		wg.count--
		if wg.count < 0 {
			return nil, fmt.Errorf("sync: negative WaitGroup counter")
		}
	case "async_wg_wait":
		if wg.count != 0 {
			return nil, fmt.Errorf("virtual WaitGroup deadlock: counter is %d", wg.count)
		}
	}
	return nil, nil
}

func (r *concreteRun) concreteWaitGroupGo(frame concreteFrame, call *ssa.CallCommon, overflow overflowMode) ([]concreteValue, error) {
	if len(call.Args) != 2 {
		return nil, fmt.Errorf("WaitGroup.Go requires a WaitGroup receiver and function argument")
	}
	wgVal, err := frame.value(call.Args[0])
	if err != nil {
		return nil, err
	}
	if _, ok := wgVal.data.(*concreteWaitGroup); !ok {
		return nil, fmt.Errorf("WaitGroup.Go requires a modeled sync.WaitGroup")
	}
	taskFn, ok := call.Args[1].(*ssa.Function)
	if !ok || len(taskFn.Params) != 0 || len(taskFn.FreeVars) != 0 || len(taskFn.Blocks) == 0 {
		return nil, fmt.Errorf("WaitGroup.Go models only static zero-argument package functions")
	}
	_, err = r.function(taskFn, nil, overflow)
	return nil, err
}
