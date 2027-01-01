package logrus

import (
	"maps"
	"time"
)

const (
	// defaultTimestampFormat is the layout used to format entry timestamps
	// when a formatter has not specified a custom TimestampFormat.
	// It follows time.RFC3339 and is applied unless timestamps are disabled.
	defaultTimestampFormat = time.RFC3339

	// defaultFields is the number of commonly included predefined log entry fields
	// (msg, level, time). It is used as a capacity hint when constructing
	// intermediate collections during formatting (for example, the fixed key list).
	//
	// It does not include the optional "logrus_error", "func", or "file" fields.
	defaultFields = 3
)

// Default key names for the default fields
const (
	FieldKeyMsg         = "msg"
	FieldKeyLevel       = "level"
	FieldKeyTime        = "time"
	FieldKeyLogrusError = "logrus_error"
	FieldKeyFunc        = "func"
	FieldKeyFile        = "file"
)

// Formatter is implemented by types that format log entries. It receives an
// [*Entry], which contains:
//
//   - entry.Message: the message passed to logging methods such as [Info], [Warn], [Error]
//   - entry.Time: the timestamp
//   - entry.Level: the log level
//
// Additional fields added with [WithField] or [WithFields] are available in
// [Entry.Data]. Format should return the formatted log entry as a byte slice,
// which is written to [Logger.Out].
type Formatter interface {
	Format(*Entry) ([]byte, error)
}

// prefixFieldClashes prefixes user fields that conflict with reserved
// field names to prevent them from being overwritten by built-in fields.
// The "fields." prefix is applied repeatedly until an unused key is found.
//
// For example:
//
//	logrus.WithField("level", 1).Info("hello")
//
// produces:
//
//	{"level":"info","fields.level":1,"msg":"hello","time":"..."}
//
// Reserved field names honor FieldMap and remain reserved even if their
// built-in values are not emitted, except for the timestamp field when
// disableTimestamp is true and caller fields when reportCaller is false.
//
// If copyOnWrite is true, data is cloned before the first modification.
// Otherwise, conflicting fields are renamed in place. The original map
// is returned unchanged if no fields conflict.
func prefixFieldClashes(data Fields, fieldMap FieldMap, reportCaller, disableTimestamp, copyOnWrite bool) Fields {
	if len(data) == 0 {
		return data
	}

	prefix := func(key string) {
		value, ok := data[key]
		if !ok {
			return
		}
		if copyOnWrite {
			data = maps.Clone(data)
			copyOnWrite = false
		}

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

	if !disableTimestamp {
		prefix(fieldMap.resolve(FieldKeyTime))
	}
	prefix(fieldMap.resolve(FieldKeyMsg))
	prefix(fieldMap.resolve(FieldKeyLevel))
	prefix(fieldMap.resolve(FieldKeyLogrusError))

	// If reportCaller is not set, 'func' and 'file' will not conflict.
	if reportCaller {
		prefix(fieldMap.resolve(FieldKeyFunc))
		prefix(fieldMap.resolve(FieldKeyFile))
	}
	return data
}
