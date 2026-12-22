package v8go_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	v8 "github.com/lantervale/v8go-tommie"
)

// plainContext is a context whose plain function tells the arguments it
// was given, and by which way it was called.
func plainContext(t *testing.T, answer func(args []any) (any, error)) *v8.Context {
	t.Helper()
	iso := v8.NewIsolate()
	ctx := v8.NewContext(iso)
	t.Cleanup(func() {
		ctx.Close()
		iso.Dispose()
	})

	plain := func(_ *v8.Context, args []any) (any, error) { return answer(args) }
	general := func(info *v8.FunctionCallbackInfo) (*v8.Value, error) {
		return v8.NewValue(iso, fmt.Sprintf("general, %d", len(info.Args())))
	}
	fn := v8.NewPlainFunctionTemplate(iso, plain, general).GetFunction(ctx)
	if err := ctx.Global().Set("plain", fn); err != nil {
		t.Fatal(err)
	}
	return ctx
}

func TestPlainFunctionArguments(t *testing.T) {
	ctx := plainContext(t, func(args []any) (any, error) { return fmt.Sprintf("%#v", args), nil })
	long := strings.Repeat("é", 2000)
	for source, want := range map[string]string{
		`plain()`:                          `[]interface {}{}`,
		`plain("a", "", "é😀", "\ud800")`:   `[]interface {}{"a", "", "é😀", "�"}`,
		`plain("a\0b")`:                    `[]interface {}{"a\x00b"}`,
		`plain(1, -0.5, 2 ** 40, NaN)`:     `[]interface {}{1, -0.5, 1.099511627776e+12, NaN}`,
		`plain(true, false, null, void 0)`: `[]interface {}{true, false, interface {}(nil), interface {}(nil)}`,
		`plain("` + long + `", 7)`:         `[]interface {}{"` + long + `", 7}`,
		`plain("a", {})`:                   `general, 2`,
		`plain(Symbol(), 1, 2)`:            `general, 3`,
	} {
		got, err := ctx.RunScript(source, "plain.js")
		if err != nil {
			t.Errorf("%.60s: %v", source, err)
			continue
		}
		if got.String() != want {
			t.Errorf("%.60s is %.80s, want %.80s", source, got, want)
		}
	}
}

func TestPlainFunctionAnswers(t *testing.T) {
	long := strings.Repeat("long é", 500)
	for _, c := range []struct {
		answer any
		script string
	}{
		{nil, `plain() === null`},
		{true, `plain() === true`},
		{false, `plain() === false`},
		{1.5, `plain() === 1.5`},
		{-3, `plain() === -3`},
		{"", `plain() === ""`},
		{"é😀\x00", `plain() === "é😀\0"`},
		{long, `plain() === "` + long + `"`},
		{v8.JSON(`[1,{"a":"b"}]`), `const l = plain(); Array.isArray(l) && l[1].a === "b"`},
	} {
		ctx := plainContext(t, func([]any) (any, error) { return c.answer, nil })
		got, err := ctx.RunScript(c.script, "plain.js")
		if err != nil {
			t.Errorf("%.40v: %v", c.answer, err)
			continue
		}
		if !got.Boolean() {
			t.Errorf("%.60s is false", c.script)
		}
	}
}

func TestPlainFunctionThrows(t *testing.T) {
	for want, answer := range map[string]func([]any) (any, error){
		"caught no": func([]any) (any, error) { return nil, errors.New("no") },
		"caught v8go: struct {} is not a plain value": func([]any) (any, error) { return struct{}{}, nil },
	} {
		ctx := plainContext(t, answer)
		got, err := ctx.RunScript(`try { plain() } catch (e) { "caught " + e }`, "plain.js")
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != want {
			t.Errorf("it gave %s, want %s", got, want)
		}
	}
}

func TestPlainFunctionKeepsNoValue(t *testing.T) {
	ctx := plainContext(t, func(args []any) (any, error) { return args[0], nil })
	before := ctx.RetainedValueCount()
	if _, err := ctx.RunScript(`for (let i = 0; i < 100; i++) plain("kept?", i); null`, "plain.js"); err != nil {
		t.Fatal(err)
	}
	if after := ctx.RetainedValueCount(); after > before+1 {
		t.Errorf("100 calls keep %d values", after-before)
	}
}

func BenchmarkPlainFunction(b *testing.B) {
	iso := v8.NewIsolate()
	defer iso.Dispose()
	ctx := v8.NewContext(iso)
	defer ctx.Close()
	plain := func(*v8.Context, []any) (any, error) { return true, nil }
	general := func(*v8.FunctionCallbackInfo) (*v8.Value, error) { return nil, nil }
	fn := v8.NewPlainFunctionTemplate(iso, plain, general).GetFunction(ctx)
	if err := ctx.Global().Set("plain", fn); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	source := fmt.Sprintf(`for (let i = 0; i < %d; ++i) plain("connected", 12)`, b.N)
	if _, err := ctx.RunScript(source, "bench.js"); err != nil {
		b.Fatal(err)
	}
}
