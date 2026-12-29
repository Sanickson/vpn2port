// Package version это версия сборки: tools/build.sh подставляет её при сборке (-ldflags -X).
package version

// Version равна "dev", если программу собрали без tools/build.sh.
var Version = "dev"
