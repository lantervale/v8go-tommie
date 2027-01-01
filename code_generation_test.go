package v8go_test

import (
	"strings"
	"testing"

	v8 "github.com/lantervale/v8go-tommie"
)

// emptyModule is the shortest WebAssembly module.
const emptyModule = `new WebAssembly.Module(new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0]))`

// textAsCode are the ways a script turns text into code.
var textAsCode = []string{
	`eval("1")`,
	`(0, eval)("1")`,
	`new Function("return 1")()`,
	`(() => {}).constructor("return 1")()`,
	`Object.getPrototypeOf(async () => {}).constructor("return 1")`,
	`Object.getPrototypeOf(function* () {}).constructor("yield 1")`,
}

func runs(t *testing.T, ctx *v8.Context, source string) string {
	t.Helper()

	if _, err := ctx.RunScript(source, "test.js"); err != nil {
		return err.Error()
	}

	return ""
}

func TestContextAllowCodeGenerationFromStrings(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext()
	defer ctx.Isolate().Dispose()
	defer ctx.Close()

	for _, source := range textAsCode {
		if err := runs(t, ctx, source); err != "" {
			t.Errorf("before: %s: %s", source, err)
		}
	}

	ctx.AllowCodeGenerationFromStrings(false)
	for _, source := range textAsCode {
		if err := runs(t, ctx, source); !strings.HasPrefix(err, "EvalError: ") {
			t.Errorf("forbidden: %s: got %q, want an EvalError", source, err)
		}
	}
	for _, source := range []string{`1 + 1`, `eval(1)`, emptyModule} {
		if err := runs(t, ctx, source); err != "" {
			t.Errorf("forbidden: %s is no code from a string: %s", source, err)
		}
	}

	ctx.AllowCodeGenerationFromStrings(true)
	if err := runs(t, ctx, `eval("1")`); err != "" {
		t.Errorf("allowed again: %s", err)
	}
}

func TestContextAllowWasmCodeGeneration(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext()
	defer ctx.Isolate().Dispose()
	defer ctx.Close()

	ctx.AllowWasmCodeGeneration(false)
	if err := runs(t, ctx, emptyModule); !strings.HasPrefix(err, "CompileError: ") {
		t.Errorf("forbidden: got %q, want a CompileError", err)
	}
	if err := runs(t, ctx, `eval("1")`); err != "" {
		t.Errorf("eval is not WebAssembly's: %s", err)
	}

	ctx.AllowWasmCodeGeneration(true)
	if err := runs(t, ctx, emptyModule); err != "" {
		t.Errorf("allowed again: %s", err)
	}
}

func TestContextCodeGenerationIsOfOneContext(t *testing.T) {
	t.Parallel()

	iso := v8.NewIsolate()
	defer iso.Dispose()
	held, free := v8.NewContext(iso), v8.NewContext(iso)
	defer held.Close()
	defer free.Close()

	held.AllowCodeGenerationFromStrings(false)
	held.AllowWasmCodeGeneration(false)

	for _, source := range []string{`eval("1")`, emptyModule} {
		if err := runs(t, held, source); err == "" {
			t.Errorf("%s runs where it is forbidden", source)
		}
		if err := runs(t, free, source); err != "" {
			t.Errorf("%s does not run in another context: %s", source, err)
		}
	}
}

func TestContextSetCodeGenerationErrors(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext()
	defer ctx.Isolate().Dispose()
	defer ctx.Close()

	ctx.AllowCodeGenerationFromStrings(false)
	ctx.AllowWasmCodeGeneration(false)
	ctx.SetCodeGenerationErrors("no text é", "no module é")

	if got, want := runs(t, ctx, `eval("1")`), "EvalError: no text é"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := runs(t, ctx, emptyModule), "CompileError: WebAssembly.Module(): no module é"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A callback may open the way for what it goes on to run, and close it again.
func TestContextAllowCodeGenerationWhileAScriptRuns(t *testing.T) {
	t.Parallel()

	iso := v8.NewIsolate()
	defer iso.Dispose()
	global := v8.NewObjectTemplate(iso)
	allow := v8.NewFunctionTemplate(iso, func(info *v8.FunctionCallbackInfo) *v8.Value {
		info.Context().AllowCodeGenerationFromStrings(info.Args()[0].Boolean())
		return nil
	})
	if err := global.Set("allow", allow); err != nil {
		t.Fatal(err)
	}
	ctx := v8.NewContext(iso, global)
	defer ctx.Close()
	ctx.AllowCodeGenerationFromStrings(false)

	value, err := ctx.RunScript(`
		const told = [];
		const tries = () => { try { told.push(eval("'runs'")); } catch (e) { told.push(e.name); } };
		tries();
		allow(true);
		tries();
		const made = new Function("return eval('1')");
		allow(false);
		tries();
		try { made(); } catch (e) { told.push("made, " + e.name); }
		told.join();
	`, "test.js")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := value.String(), "EvalError,runs,EvalError,made, EvalError"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// ownFunction is the engine's own function of that name.
func ownFunction(t *testing.T, ctx *v8.Context, name string) *v8.Function {
	t.Helper()

	value, err := ctx.RunScript(name, "own.js")
	if err != nil {
		t.Fatal(err)
	}
	fn, err := value.AsFunction()
	if err != nil {
		t.Fatal(err)
	}
	return fn
}

// generate calls fn with text, and is its value, or its error.
func generate(t *testing.T, ctx *v8.Context, fn *v8.Function, text string) string {
	t.Helper()

	given, err := v8.NewValue(ctx.Isolate(), text)
	if err != nil {
		t.Fatal(err)
	}
	value, err := fn.CallGeneratingCode(v8.Undefined(ctx.Isolate()), given)
	if err != nil {
		return err.Error()
	}
	return value.String()
}

func TestFunctionCallGeneratingCode(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext()
	defer ctx.Isolate().Dispose()
	defer ctx.Close()
	evals, makes := ownFunction(t, ctx, "eval"), ownFunction(t, ctx, "Function")
	ctx.AllowCodeGenerationFromStrings(false)
	if err := runs(t, ctx, `
		const real = eval, tries = (text) => { try { return real(text); } catch (e) { return e.name; } };
	`); err != "" {
		t.Fatal(err)
	}

	for text, want := range map[string]string{
		"1 + 1":             "2",
		"":                  "undefined",
		"tries('1')":        "EvalError",
		"tries('1') + real": "EvalErrorfunction eval() { [native code] }",
		"this is no code":   "SyntaxError: Unexpected identifier 'is'",
		"throw 1":           "1",
	} {
		if got := generate(t, ctx, evals, text); got != want {
			t.Errorf("eval of %q: got %q, want %q", text, got, want)
		}
		generate(t, ctx, makes, text)
		if got := runs(t, ctx, `if (tries("1") !== "EvalError") throw new Error("it is still open")`); got != "" {
			t.Errorf("after %q: %s", text, got)
		}
	}
}

// What the call does not use is gone before anything of the scripts' runs: here it fails before V8 asks of its
// text, which is too long with what Function puts round it.
func TestFunctionCallGeneratingCodeLeavesNothingBehind(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext()
	defer ctx.Isolate().Dispose()
	defer ctx.Close()
	makes := ownFunction(t, ctx, "Function")
	ctx.AllowCodeGenerationFromStrings(false)
	if err := runs(t, ctx, `
		const real = eval, told = [];
		const tries = (where) => { try { told.push(where + real("' GOT IN'")); } catch (e) { told.push(where); } };
		Error.prepareStackTrace = () => { tries("prepareStackTrace"); return "x"; };
		for (const kind of [Error, RangeError, SyntaxError, EvalError]) {
			Object.defineProperty(kind.prototype, "toString", { value() { tries("toString"); return "x"; } });
		}
	`); err != "" {
		t.Fatal(err)
	}

	generate(t, ctx, makes, strings.Repeat(" ", 1<<29-24-10))

	value, err := ctx.RunScript(`[...new Set(told)].sort().join()`, "told.js")
	if err != nil {
		t.Fatal(err)
	}
	if got := value.String(); strings.Contains(got, "GOT IN") || !strings.Contains(got, "toString") {
		t.Errorf("as its error was read: %q, want tries that failed", got)
	}
}

func TestFunctionCallGeneratingCodeRunsNoMicrotaskMeanwhile(t *testing.T) {
	t.Parallel()

	iso := v8.NewIsolate()
	defer iso.Dispose()
	ctx := v8.NewContext(iso)
	defer ctx.Close()
	queues := ownFunction(t, ctx, `(() => { Promise.resolve().then(() => tries("microtask")); })`)
	ctx.AllowCodeGenerationFromStrings(false)
	if err := runs(t, ctx, `
		const real = eval, told = [];
		const tries = (where) => { try { told.push(where + real("' GOT IN'")); } catch (e) { told.push(where); } };
	`); err != "" {
		t.Fatal(err)
	}

	// It turns no text into code, so what it was allowed is left when it ends.
	generate(t, ctx, queues, "")

	value, err := ctx.RunScript(`told.join()`, "told.js")
	if err != nil {
		t.Fatal(err)
	}
	if got := value.String(); strings.Contains(got, "GOT IN") {
		t.Errorf("the microtasks found it open: %q", got)
	}
	value, err = ctx.RunScript(`told.join()`, "told.js")
	if err != nil {
		t.Fatal(err)
	}
	if got := value.String(); got != "microtask" {
		t.Errorf("with the next call: got %q, want them run, and refused", got)
	}
}
