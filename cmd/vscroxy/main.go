// The desktop app's executable. Without arguments it opens the app;
// --proxy-guard runs the helper that restores the system proxy if the app
// exits without doing so, and --version prints the version.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/baba983/vscroxy/internal/app"
	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/clientsetup"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/internal/version"
)

var errHelp = errors.New("usage: " + brand.Name + " [--user-data-dir PATH] [--log-level LEVEL] [--version] [--help]")

func main() {
	if len(os.Args) >= 3 && os.Args[1] == clientsetup.ContainerFlag {
		if err := clientsetup.RunContainer(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	guard, showVersion, logLevel, err := parseLaunchArgs(os.Args[1:])
	if errors.Is(err, errHelp) {
		fmt.Println(errHelp)
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	if showVersion {
		fmt.Println(brand.Name + " " + version.String())
		return
	}
	if logLevel != "" {
		// The flag wins over settings.json for this run and is never saved.
		if err := applog.SetFlagLevel(logLevel); err != nil {
			log.Fatal(err)
		}
	}
	if guard != nil {
		if len(guard) != 3 {
			log.Fatal("proxy guard needs a journal path, a target and a bypass list")
		}
		// The guard writes its own journal; the desktop's crash file is not
		// part of that mode.
		if err := system.GuardProxy(guard[0], guard[1], guard[2], os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	// A fatal panic on the UI thread would otherwise reach only stderr, which a
	// launched app does not keep. The runtime writes it to the log directory,
	// and the next launch reports it once.
	if root, err := datadir.Root(); err != nil {
		log.Printf("crash output unavailable: %v", err)
	} else {
		// A factory reset moves the data root aside before any file in it
		// opens. A move that fails keeps the request for the next launch.
		if _, err := datadir.ApplyReset(root); err != nil {
			log.Printf("factory reset postponed: %v", err)
		}
		if err := applog.SetCrashOutput(root); err != nil {
			log.Printf("crash output unavailable: %v", err)
		}
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// parseLaunchArgs reads the flags that the proxy guard and the desktop share.
// The guard's positional arguments start at --proxy-guard and belong to it.
func parseLaunchArgs(args []string) (guard []string, showVersion bool, logLevel string, err error) {
argsLoop:
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-help", "-h":
			return nil, false, "", errHelp
		case "--user-data-dir", "-user-data-dir":
			if i+1 == len(args) {
				return nil, false, "", errors.New("--user-data-dir needs a path")
			}
			i++
			datadir.SetFlag(args[i])
		case "--log-level", "-log-level":
			if i+1 == len(args) {
				return nil, false, "", errors.New("--log-level needs a level")
			}
			i++
			if args[i] == "" {
				return nil, false, "", errors.New("--log-level needs a level")
			}
			logLevel = args[i]
		case "--version", "-version":
			showVersion = true
		case "--proxy-guard":
			return args[i+1:], showVersion, logLevel, nil
		default:
			for _, prefix := range []string{"--log-level=", "-log-level="} {
				if value, ok := strings.CutPrefix(args[i], prefix); ok {
					if value == "" {
						return nil, false, "", errors.New("--log-level needs a level")
					}
					logLevel = value
					continue argsLoop
				}
			}
			if value, ok := datadir.FlagValue(args[i]); ok {
				if value == "" {
					return nil, false, "", errors.New("--user-data-dir needs a path")
				}
				datadir.SetFlag(value)
			} else if strings.HasPrefix(args[i], "-") && !strings.HasPrefix(args[i], "-psn_") {
				return nil, false, "", fmt.Errorf("unknown option %q; try --help", strings.SplitN(args[i], "=", 2)[0])
			}
		}
	}
	return nil, showVersion, logLevel, nil
}
