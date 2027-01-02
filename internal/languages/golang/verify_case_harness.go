package golang

const verifyHarnessImports = `adomniaVerifyJSON "encoding/json"
adomniaVerifyFmt "fmt"
adomniaVerifyMath "math"
adomniaVerifyOS "os"
adomniaVerifyReflect "reflect"
adomniaVerifyTesting "testing"
`

// verifyHarness records the outcome of the call. It avoids generics, any and min, so that it compiles in a
// module of any Go version, and it writes a file because the program may print anything on stdout.
const verifyHarness = `
// What follows records the result in a temporary file.

var adomniaVerifyPath = adomniaVerifyOS.Getenv("` + verifyResultVariable + `")

type adomniaVerifyValue struct {
	Type, Text, Expected string
	Matches              *bool
	Rounded              bool
}

type adomniaVerifyRecord struct {
	Step                    string
	Panicked, Refused, Done bool
	Panic                   string
	Values                  []adomniaVerifyValue
}

type adomniaVerifyRefusal string

func (run *adomniaVerifyRecord) step(name string) {
	run.Step = name
	run.save()
}

func (run *adomniaVerifyRecord) save() {
	data, err := adomniaVerifyJSON.Marshal(run)
	if err == nil {
		err = adomniaVerifyOS.WriteFile(adomniaVerifyPath+".tmp", data, 0600)
	}
	if err == nil {
		err = adomniaVerifyOS.Rename(adomniaVerifyPath+".tmp", adomniaVerifyPath)
	}
	if err != nil {
		adomniaVerifyFmt.Println("adOmnia could not record the result:", err)
	}
}

func (run *adomniaVerifyRecord) finish() {
	cause := recover()
	refusal, refused := cause.(adomniaVerifyRefusal)
	switch {
	case refused:
		run.Refused, run.Panic = true, string(refusal)
	case cause != nil:
		run.Panicked, run.Panic = true, adomniaVerifyClip(adomniaVerifyFmt.Sprint(cause))
	default:
		run.Done = run.Step == "returned"
	}
	run.save()
}

// adomniaVerifyPlain refuses an error that carries a function: the code under test could call it.
func adomniaVerifyPlain(name string, value error) {
	if adomniaVerifyHoldsFunction(adomniaVerifyReflect.ValueOf(value), map[adomniaVerifyVisit]bool{}) {
		panic(adomniaVerifyRefusal(name))
	}
}

type adomniaVerifyVisit struct {
	address uintptr
	of      adomniaVerifyReflect.Type
}

func adomniaVerifyHoldsFunction(value adomniaVerifyReflect.Value, seen map[adomniaVerifyVisit]bool) bool {
	switch value.Kind() {
	case adomniaVerifyReflect.Ptr, adomniaVerifyReflect.Map, adomniaVerifyReflect.Slice:
		visit := adomniaVerifyVisit{value.Pointer(), value.Type()}
		if value.IsNil() || seen[visit] {
			return false
		}
		seen[visit] = true
	}
	switch value.Kind() {
	case adomniaVerifyReflect.Func:
		return !value.IsNil()
	case adomniaVerifyReflect.Ptr, adomniaVerifyReflect.Interface:
		return adomniaVerifyHoldsFunction(value.Elem(), seen)
	case adomniaVerifyReflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			if adomniaVerifyHoldsFunction(value.Field(i), seen) {
				return true
			}
		}
	case adomniaVerifyReflect.Slice, adomniaVerifyReflect.Array:
		for i := 0; i < value.Len(); i++ {
			if adomniaVerifyHoldsFunction(value.Index(i), seen) {
				return true
			}
		}
	case adomniaVerifyReflect.Map:
		for _, key := range value.MapKeys() {
			if adomniaVerifyHoldsFunction(key, seen) || adomniaVerifyHoldsFunction(value.MapIndex(key), seen) {
				return true
			}
		}
	}
	return false
}

func (run *adomniaVerifyRecord) value(name string, got interface{}) {
	run.Values = append(run.Values, adomniaVerifyValue{Type: name, Text: adomniaVerifyText(got)})
}

func (run *adomniaVerifyRecord) compare(index int, got, want interface{}) {
	shown := &run.Values[index]
	shown.Expected = adomniaVerifyText(want)
	gotError, isError := got.(*error)
	if isError {
		wantError := *want.(*error)
		matches := *gotError == nil && wantError == nil
		if *gotError != nil && wantError != nil {
			matches = (*gotError).Error() == wantError.Error()
		}
		shown.Matches = &matches
		return
	}
	left, right := adomniaVerifyReflect.ValueOf(got).Elem(), adomniaVerifyReflect.ValueOf(want).Elem()
	matches := adomniaVerifyReflect.DeepEqual(left.Interface(), right.Interface())
	if left.Kind() == adomniaVerifyReflect.Float32 || left.Kind() == adomniaVerifyReflect.Float64 {
		exact := matches
		matches = adomniaVerifyClose(left.Float(), right.Float())
		shown.Rounded = matches && !exact && left.Float() == left.Float()
	}
	seen := map[adomniaVerifyVisit]bool{}
	if !matches && (adomniaVerifyHoldsFunction(left, seen) || adomniaVerifyHoldsFunction(right, seen)) {
		return // functions cannot be compared
	}
	shown.Matches = &matches
}

func adomniaVerifyClose(left, right float64) bool {
	if left == right || left != left && right != right {
		return true
	}
	if adomniaVerifyMath.IsInf(left, 0) || adomniaVerifyMath.IsInf(right, 0) {
		return false
	}
	return adomniaVerifyMath.Abs(left-right) <= 1e-9*adomniaVerifyMath.Max(adomniaVerifyMath.Abs(left), adomniaVerifyMath.Abs(right))
}

func adomniaVerifyText(pointer interface{}) string {
	if value, ok := pointer.(*error); ok && *value != nil {
		return adomniaVerifyClip(adomniaVerifyFmt.Sprintf("%q", adomniaVerifyFmt.Sprint(*value)))
	}
	value := adomniaVerifyReflect.ValueOf(pointer).Elem().Interface()
	if value == nil {
		return "nil"
	}
	return adomniaVerifyClip(adomniaVerifyFmt.Sprintf("%#v", value))
}

func adomniaVerifyClip(text string) string {
	if len(text) > 4096 {
		return text[:4096] + "..."
	}
	return text
}
`
