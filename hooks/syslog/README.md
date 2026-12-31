# Syslog Hooks for Logrus

## Usage

Use `NewSyslogHook` to send log entries to a remote syslog server.

See the [remote syslog example](https://pkg.go.dev/github.com/sirupsen/logrus/hooks/syslog#example-NewSyslogHook).

To connect to the local syslog daemon (for example, `/dev/log`, `/var/run/syslog`, or `/var/run/log`), pass empty strings for the network and address arguments.

See the [local syslog example](https://pkg.go.dev/github.com/sirupsen/logrus/hooks/syslog#example-NewSyslogHook-Local).

### Different log levels for local and remote logging

By default, the syslog hook handles all log levels, regardless of the `priority` argument passed to `NewSyslogHook`.

To restrict which log levels are sent to syslog, define a custom hook that embeds `*SyslogHook` and overrides its `Levels` method to return the desired log levels.

See the [custom log levels example](https://pkg.go.dev/github.com/sirupsen/logrus/hooks/syslog#example-NewSyslogHook-CustomLevels), which enables debug-level logging locally while sending only warnings and more severe messages to syslog.
