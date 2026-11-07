package logrus

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var baseTimestamp = time.Now()

// TextFormatter formats logs into text.
//
// Output is logfmt-like: key=value pairs separated by spaces. Fields from
// [Entry.Data] are included together with the standard fields derived from the
// entry. If a field conflicts with a standard field, it is prefixed with
// "fields.". Standard field names can be customized through FieldMap.
//
// Field keys are written as-is (unquoted and unescaped) in the plain
// (non-colored) format; only field values may be quoted depending on
// DisableQuote, ForceQuote, QuoteEmptyFields, and the value content.
//
// When colors are enabled, ANSI escape sequences may be added for presentation.
// For fully escaped structured output (including safe keys), use JSONFormatter.
type TextFormatter struct {
	// Set to true to bypass checking for a TTY before outputting colors.
	ForceColors bool

	// Force disabling colors.
	DisableColors bool

	// Force quoting of all values
	ForceQuote bool

	// DisableQuote disables quoting for all values.
	// DisableQuote will have a lower priority than ForceQuote.
	// If both of them are set to true, quote will be forced on all values.
	DisableQuote bool

	// Override coloring based on CLICOLOR and CLICOLOR_FORCE. - https://bixense.com/clicolors/
	EnvironmentOverrideColors bool

	// Disable timestamp logging. useful when output is redirected to logging
	// system that already adds timestamps.
	DisableTimestamp bool

	// Enable logging the full timestamp when a TTY is attached instead of just
	// the time passed since beginning of execution.
	FullTimestamp bool

	// TimestampFormat to use for display when a full timestamp is printed.
	// The format to use is the same than for time.Format or time.Parse from the standard
	// library.
	// The standard Library already provides a set of predefined format.
	TimestampFormat string

	// The fields are sorted by default for a consistent output. For applications
	// that log extremely frequently and don't use the JSON formatter this may not
	// be desired.
	DisableSorting bool

	// The keys sorting function, when uninitialized it uses slices.Sort.
	SortingFunc func([]string)

	// Disables the truncation of the level text to 4 characters.
	DisableLevelTruncation bool

	// PadLevelText Adds padding the level text so that all the levels output at the same length
	// PadLevelText is a superset of the DisableLevelTruncation option
	PadLevelText bool

	// QuoteEmptyFields will wrap empty fields in quotes if true
	QuoteEmptyFields bool

	// Whether the logger's out is to a terminal. Don't use this field
	// directly; use TextFormatter.isTerminal instead.
	terminal bool

	// FieldMap allows users to customize the names of keys for default fields.
	// Mapped keys are written as-is, so they should be safe for plain-text output.
	//
	// As an example:
	//
	// formatter := &TextFormatter{
	// 	FieldMap: FieldMap{
	// 		FieldKeyTime:  "@timestamp",
	// 		FieldKeyLevel: "@level",
	// 		FieldKeyMsg:   "@message",
	// 	},
	// }
	FieldMap FieldMap

	// CallerPrettyfier can be set by the user to modify the content
	// of the function and file keys in the data when ReportCaller is
	// activated. If any of the returned value is the empty string the
	// corresponding key will be removed from fields.
	CallerPrettyfier func(*runtime.Frame) (function string, file string)

	terminalInitOnce sync.Once
}

func (f *TextFormatter) isTerminal(entry *Entry) bool {
	if entry == nil || entry.Logger == nil {
		// Don't run the terminalInitOnce without a logger, otherwise we'd
		// cache the default (false) forever even if a logger is attached
		// later.
		return false
	}

	f.terminalInitOnce.Do(func() {
		entry.Logger.mu.Lock()
		out := entry.Logger.Out
		entry.Logger.mu.Unlock()

		f.terminal = checkIfTerminal(out)
	})

	return f.terminal
}

func (f *TextFormatter) isColored(isTerminal bool) bool {
	if f.DisableColors {
		return false
	}

	colored := f.ForceColors || isTerminal
	if !f.EnvironmentOverrideColors {
		return colored
	}
	if force, ok := os.LookupEnv("CLICOLOR_FORCE"); ok {
		return force != "0"
	}
	if os.Getenv("CLICOLOR") == "0" {
		return false
	}
	return colored
}

// Format renders a single log entry
func (f *TextFormatter) Format(entry *Entry) ([]byte, error) {
	isColored := f.isColored(f.isTerminal(entry))

	caller := entry.Caller
	hasCaller := caller != nil
	// The formatter does not change data, so copy it only when a key
	// must be renamed.
	data := entry.Data
	if i, v := firstFieldClash(data, f.FieldMap, hasCaller, f.DisableTimestamp); i >= 0 {
		data = make(Fields, len(entry.Data))
		maps.Copy(data, entry.Data)
		prefixFieldClashesFrom(data, f.FieldMap, hasCaller, f.DisableTimestamp, i, v)
	}

	// Use stack-backed storage for small entries to avoid a heap allocation.
	var scratch [16]string
	keys := scratch[:0]
	if len(data) > len(scratch) {
		keys = make([]string, 0, len(data))
	}
	for k := range data {
		keys = append(keys, k)
	}

	b := entry.Buffer
	if b == nil {
		b = new(bytes.Buffer)
	}

	// Estimate the output size to avoid repeated buffer growth.
	// Colored output requires additional space for message padding
	// and ANSI escape sequences.
	if isColored {
		b.Grow(max(44, len(entry.Message)) + 32 + len(keys)*24)
		f.printColored(b, entry, keys, data)
	} else {
		b.Grow(len(entry.Message) + 32 + len(keys)*16)
		f.printPlain(b, entry, keys, data)
	}

	return b.Bytes(), nil
}

// clashKeys are the default fields in the order that prefixFieldClashes
// renames them. The first is skipped when timestamps are disabled,
// and the last two clash only when the entry has a caller.
var clashKeys = [...]fieldKey{
	FieldKeyTime,
	FieldKeyMsg,
	FieldKeyLevel,
	FieldKeyLogrusError,
	FieldKeyFunc,
	FieldKeyFile,
}

func clashKeysFor(reportCaller, disableTimestamp bool) []fieldKey {
	keys := clashKeys[:]
	if !reportCaller {
		keys = keys[:4]
	}
	if disableTimestamp {
		keys = keys[1:]
	}
	return keys
}

// firstFieldClash returns the index in the active clash keys of the
// first reserved field that is also a key in data, and its value.
// It returns -1 if no key clashes.
func firstFieldClash(data Fields, fieldMap FieldMap, reportCaller, disableTimestamp bool) (int, any) {
	if len(data) == 0 {
		return -1, nil
	}
	for i, k := range clashKeysFor(reportCaller, disableTimestamp) {
		if v, ok := data[fieldMap.resolve(k)]; ok {
			return i, v
		}
	}
	return -1, nil
}

// prefixFieldClashesFrom renames conflicting fields starting at index i
// in the active clash keys. v is the value of the first conflicting
// field returned by firstFieldClash.
func prefixFieldClashesFrom(data Fields, fieldMap FieldMap, reportCaller, disableTimestamp bool, i int, v any) {
	prefix := func(key string, value any) {
		// The caller may have supplied both "level" and "fields.level".
		dest := key
		for {
			dest = "fields." + dest
			if _, exists := data[dest]; !exists {
				break
			}
		}
		data[dest] = value
		delete(data, key)
	}

	keys := clashKeysFor(reportCaller, disableTimestamp)
	prefix(fieldMap.resolve(keys[i]), v)
	for _, k := range keys[i+1:] {
		key := fieldMap.resolve(k)
		if v, ok := data[key]; ok {
			prefix(key, v)
		}
	}
}

func (f *TextFormatter) printPlain(b *bytes.Buffer, entry *Entry, keys []string, data Fields) {
	caller := entry.Caller
	hasCaller := caller != nil

	// Use stack-backed storage for small entries, including built-in fields.
	var scratch [16]string
	fixedKeys := scratch[:0]
	if len(keys)+defaultFields > len(scratch) {
		fixedKeys = make([]string, 0, len(keys)+defaultFields)
	}

	if !f.DisableTimestamp {
		fixedKeys = append(fixedKeys, f.FieldMap.resolve(FieldKeyTime))
	}
	fixedKeys = append(fixedKeys, f.FieldMap.resolve(FieldKeyLevel))
	if entry.Message != "" {
		fixedKeys = append(fixedKeys, f.FieldMap.resolve(FieldKeyMsg))
	}
	if entry.err != "" {
		fixedKeys = append(fixedKeys, f.FieldMap.resolve(FieldKeyLogrusError))
	}

	var funcVal, fileVal string
	if caller != nil {
		if f.CallerPrettyfier != nil {
			funcVal, fileVal = f.CallerPrettyfier(caller)
		} else {
			funcVal = caller.Function
			fileVal = caller.File + ":" + strconv.FormatInt(int64(caller.Line), 10)
		}

		if funcVal != "" {
			fixedKeys = append(fixedKeys, f.FieldMap.resolve(FieldKeyFunc))
		}
		if fileVal != "" {
			fixedKeys = append(fixedKeys, f.FieldMap.resolve(FieldKeyFile))
		}
	}

	if !f.DisableSorting {
		if f.SortingFunc == nil {
			// Default sorting does not sort the "fixed keys";
			// see https://github.com/sirupsen/logrus/commit/73bc94e60c753099e8bae902f81fbd6e7dd95f26
			slices.Sort(keys)
			fixedKeys = append(fixedKeys, keys...)
		} else {
			fixedKeys = append(fixedKeys, keys...)

			// Pass a copy to the callback, which may retain the slice.
			// This prevents the original backing array from escaping to the heap.
			//
			// TODO: Build the key slice directly on the heap when using a custom
			// sorting function to avoid the additional allocation and copying.
			sorted := slices.Clone(fixedKeys)
			f.SortingFunc(sorted)
			copy(fixedKeys, sorted)
		}
	} else {
		fixedKeys = append(fixedKeys, keys...)
	}

	for _, key := range fixedKeys {
		// Keys are written verbatim. Only values are quoted or escaped.
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(key)
		b.WriteByte('=')

		switch {
		case !f.DisableTimestamp && key == f.FieldMap.resolve(FieldKeyTime):
			format := f.TimestampFormat
			if format == "" {
				format = defaultTimestampFormat
			}
			f.appendString(b, entry.Time.Format(format))
		case key == f.FieldMap.resolve(FieldKeyLevel):
			f.appendString(b, entry.Level.String())
		case key == f.FieldMap.resolve(FieldKeyMsg):
			f.appendString(b, entry.Message)
		case key == f.FieldMap.resolve(FieldKeyLogrusError):
			f.appendString(b, entry.err)
		case hasCaller && key == f.FieldMap.resolve(FieldKeyFunc):
			f.appendString(b, funcVal)
		case hasCaller && key == f.FieldMap.resolve(FieldKeyFile):
			f.appendString(b, fileVal)
		default:
			f.appendValue(b, data[key])
		}
	}

	b.WriteByte('\n')
}

func (f *TextFormatter) printColored(b *bytes.Buffer, entry *Entry, keys []string, data Fields) {
	// Remove a single newline if it already exists in the message to keep
	// the behavior of logrus text_formatter the same as the stdlib log package
	message := strings.TrimSuffix(entry.Message, "\n")

	b.WriteString(levelPrefix(entry.Level, f.DisableLevelTruncation, f.PadLevelText))

	switch {
	case f.DisableTimestamp:
	case !f.FullTimestamp:
		b.WriteByte('[')
		elapsed := int64(int(entry.Time.Sub(baseTimestamp) / time.Second))
		var scratch [20]byte
		buf := strconv.AppendInt(scratch[:0], elapsed, 10)

		// Match the sign-aware zero padding of fmt's %04d.
		width := 4
		if elapsed < 0 {
			b.WriteByte('-')
			buf = buf[1:]
			width--
		}
		for i := len(buf); i < width; i++ {
			b.WriteByte('0')
		}
		b.Write(buf)
		b.WriteByte(']')
	default:
		timestampFormat := f.TimestampFormat
		if timestampFormat == "" {
			timestampFormat = defaultTimestampFormat
		}
		b.WriteByte('[')
		b.Write(entry.Time.AppendFormat(b.AvailableBuffer(), timestampFormat))
		b.WriteByte(']')
	}

	if caller := entry.Caller; caller != nil {
		if f.CallerPrettyfier != nil {
			funcVal, fileVal := f.CallerPrettyfier(caller)
			b.WriteString(fileVal)
			if fileVal != "" && funcVal != "" {
				b.WriteByte(' ')
			}
			b.WriteString(funcVal)
		} else {
			b.WriteString(caller.File)
			b.WriteByte(':')
			b.Write(strconv.AppendInt(b.AvailableBuffer(), int64(caller.Line), 10))
			if caller.Function != "" {
				b.WriteByte(' ')
				b.WriteString(caller.Function)
				b.WriteString("()")
			}
		}
	}

	b.WriteByte(' ')
	b.WriteString(message)

	// Match the rune-based padding of fmt's %-44s.
	for i := utf8.RuneCountInString(message); i < 44; i++ {
		b.WriteByte(' ')
	}
	b.WriteByte(' ')

	if !f.DisableSorting {
		if f.SortingFunc == nil {
			slices.Sort(keys)
		} else {
			// Pass a copy to the callback, which may retain the slice.
			// This prevents the original backing array from escaping to the heap.
			//
			// TODO: Build the key slice directly on the heap when using a custom
			// sorting function to avoid the additional allocation and copying.
			sorted := slices.Clone(keys)
			f.SortingFunc(sorted)
			copy(keys, sorted)
		}
	}

	// Keys use the same color as the level-prefix.
	for _, k := range keys {
		b.WriteByte(' ')
		b.WriteString(colorize(entry.Level, k))
		b.WriteByte('=')
		f.appendValue(b, data[k])
	}

	b.WriteByte('\n')
}

func (f *TextFormatter) appendValue(b *bytes.Buffer, value any) {
	// Scratch buffer large enough for numeric values and short formatted
	// values, avoiding allocations in common cases.
	var raw [64]byte

	// Fast paths.
	switch v := value.(type) {
	case string:
		f.appendString(b, v)
		return
	case []byte:
		f.appendBytes(b, v)
		return
	case bool:
		f.appendBytes(b, strconv.AppendBool(raw[:0], v))
		return
	case nil:
		f.appendString(b, "<nil>")
		return
	case fmt.Formatter:
		f.appendBytes(b, fmt.Append(raw[:0], v))
		return
	case error:
		f.appendError(b, v)
		return
	case fmt.Stringer:
		f.appendStringer(b, v)
		return
	}

	// Handle common primitives.
	var num []byte

	switch v := value.(type) {
	case int:
		num = strconv.AppendInt(raw[:0], int64(v), 10)
	case int8:
		num = strconv.AppendInt(raw[:0], int64(v), 10)
	case int16:
		num = strconv.AppendInt(raw[:0], int64(v), 10)
	case int32:
		num = strconv.AppendInt(raw[:0], int64(v), 10)
	case int64:
		num = strconv.AppendInt(raw[:0], v, 10)

	case uint:
		num = strconv.AppendUint(raw[:0], uint64(v), 10)
	case uint8:
		num = strconv.AppendUint(raw[:0], uint64(v), 10)
	case uint16:
		num = strconv.AppendUint(raw[:0], uint64(v), 10)
	case uint32:
		num = strconv.AppendUint(raw[:0], uint64(v), 10)
	case uint64:
		num = strconv.AppendUint(raw[:0], v, 10)
	case uintptr:
		num = strconv.AppendUint(raw[:0], uint64(v), 10)

	case float32:
		num = strconv.AppendFloat(raw[:0], float64(v), 'g', -1, 32)
	case float64:
		num = strconv.AppendFloat(raw[:0], v, 'g', -1, 64)

	default:
		f.appendBytes(b, fmt.Append(raw[:0], value))
		return
	}

	f.appendNumeric(b, num)
}

func (f *TextFormatter) appendString(b *bytes.Buffer, s string) {
	quote := f.ForceQuote || (f.QuoteEmptyFields && len(s) == 0) || (!f.DisableQuote && needsQuoting(s))
	if !quote {
		b.WriteString(s)
		return
	}
	if len(s) == 0 {
		b.WriteString(`""`)
		return
	}

	appendQuoted(b, s)
}

func (f *TextFormatter) appendBytes(b *bytes.Buffer, bs []byte) {
	quote := f.ForceQuote || (f.QuoteEmptyFields && len(bs) == 0) || (!f.DisableQuote && needsQuotingBytes(bs))
	if !quote {
		b.Write(bs)
		return
	}
	if len(bs) == 0 {
		b.WriteString(`""`)
		return
	}

	appendQuoted(b, string(bs))
}

func appendQuoted(b *bytes.Buffer, s string) {
	// Keep the stack scratch space for small buffers. Escaping can still
	// expand the result beyond the available space.
	var tmp [128]byte
	dst := tmp[:0]
	if b.Available() >= len(tmp) && b.Available() >= len(s)+2 {
		dst = b.AvailableBuffer()
	}
	b.Write(strconv.AppendQuote(dst, s))
}

func (f *TextFormatter) appendNumeric(b *bytes.Buffer, out []byte) {
	if f.ForceQuote {
		var tmp [128]byte
		b.Write(strconv.AppendQuote(tmp[:0], string(out)))
		return
	}
	b.Write(out)
}

func (f *TextFormatter) appendError(b *bytes.Buffer, v error) {
	defer f.recoverValue(b, v, "Error")

	f.appendString(b, v.Error())
}

func (f *TextFormatter) appendStringer(b *bytes.Buffer, v fmt.Stringer) {
	defer f.recoverValue(b, v, "String")

	f.appendString(b, v.String())
}

func (f *TextFormatter) recoverValue(b *bytes.Buffer, v any, method string) {
	if r := recover(); r != nil {
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Pointer && rv.IsNil() {
			f.appendString(b, "<nil>")
		} else {
			f.appendString(b, fmt.Sprintf("%%!v(PANIC=%s method: %v)", method, r))
		}
	}
}

// needsQuoting returns true if the string contains any byte that
// requires quoting. It returns false when every byte is "safe" according
// to isSafeByte.
func needsQuoting(s string) bool {
	// use an index loop (avoid rune decoding).
	for i := range len(s) {
		c := s[i]
		if !isSafeByte(c) {
			return true
		}
	}
	return false
}

// needsQuotingBytes returns true if the byte slice contains any byte that
// requires quoting. It returns false when every byte is "safe" according
// to isSafeByte.
func needsQuotingBytes(bs []byte) bool {
	for _, c := range bs {
		if !isSafeByte(c) {
			return true
		}
	}
	return false
}

// isSafeByte returns true if the byte is allowed unquoted (ASCII and in the allowlist).
// It purposely uses byte arithmetic (no runes) for performance.
func isSafeByte(ch byte) bool {
	ok := ch < 0x80 && ((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9'))
	if ok {
		return true
	}
	switch ch {
	case '-', '.', '_', '/', '@', '^', '+':
		return true
	default:
		return false
	}
}
