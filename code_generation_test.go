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

func TestContextAllowNextCodeGenerationFromStrings(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext()
	defer ctx.Isolate().Dispose()
	defer ctx.Close()
	ctx.AllowCodeGenerationFromStrings(false)

	ctx.AllowNextCodeGenerationFromStrings(true)
	value, err := ctx.RunScript(`
		const tries = (text) => { try { return eval(text); } catch (e) { return e.name; } };
		[tries("tries('1')"), tries("2")].join()`, "test.js")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := value.String(), "EvalError,EvalError"; got != want {
		t.Errorf("a text in the one let through, and the one after it: got %q, want %q", got, want)
	}

	for _, source := range textAsCode {
		ctx.AllowNextCodeGenerationFromStrings(true)
		if err := runs(t, ctx, source); err != "" {
			t.Errorf("the next: %s: %s", source, err)
		}
		if err := runs(t, ctx, source); !strings.HasPrefix(err, "EvalError: ") {
			t.Errorf("the one after: %s: got %q, want an EvalError", source, err)
		}
	}

	// One that is no code was the next all the same.
	ctx.AllowNextCodeGenerationFromStrings(true)
	if err := runs(t, ctx, `eval("this is no code")`); !strings.HasPrefix(err, "SyntaxError: ") {
		t.Errorf("no code: got %q, want a SyntaxError", err)
	}
	if err := runs(t, ctx, `eval("1")`); !strings.HasPrefix(err, "EvalError: ") {
		t.Errorf("after one that is no code: got %q, want an EvalError", err)
	}

	// What is no text takes nothing of it, and runs nothing.
	ctx.AllowNextCodeGenerationFromStrings(true)
	if err := runs(t, ctx, `
		const given = { toString() { throw new Error("asked for its text"); } };
		if (eval(given) !== given || eval(1) !== 1) throw new Error("not given back");
		eval("1");
	`); err != "" {
		t.Errorf("no text first: %s", err)
	}

	ctx.AllowNextCodeGenerationFromStrings(true)
	ctx.AllowNextCodeGenerationFromStrings(false)
	if err := runs(t, ctx, `eval("1")`); !strings.HasPrefix(err, "EvalError: ") {
		t.Errorf("taken back: got %q, want an EvalError", err)
	}
}
