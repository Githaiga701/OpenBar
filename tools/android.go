//go:build ignore

// Command android builds OpenBar's Android app, signed with the upload
// keystore when one is given and with the debug key when it is not.
//
//	go run tools/android.go                                    # debug-signed
//	go run tools/android.go -platform android/arm64,android/x86_64
//
// A release build needs the keystore's password in the environment, and the
// keystore itself:
//
//	$env:MYGO_ANDROID_KEYSTORE_PASSWORD = '<password>'
//	go run tools/android.go -keystore C:\path\to\openbar-upload.jks
//
// The keystore is never committed and never left in work/mygo.json: its path
// and alias are patched in for the build and the file restored after, so a
// debug build without any of this works exactly as before.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// mygoCLIVersion is the mygo CLI to run when it is not on the PATH.
const mygoCLIVersion = "v1.0.0-beta.11"

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "android: "+format+"\n", args...)
	os.Exit(1)
}

// envOr is the environment's key, or def when it is unset or blank.
func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func splitNonEmpty(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func runCmd(dir string, extraEnv []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), extraEnv...)
	return cmd.Run()
}

// findWork is work/'s directory and the path to its mygo.json, from the
// repository root or from work/ itself.
func findWork() (dir, config string) {
	for _, d := range []string{"work", "../work", "."} {
		cfg := filepath.Join(d, "mygo.json")
		if _, err := os.Stat(cfg); err == nil {
			return d, cfg
		}
	}
	fatalf("work/mygo.json not found: run from the repository root or work/")
	return
}

// patchKeystore writes the keystore and alias into mygo.json's android
// section for the build, and returns restoring it: the file's own bytes and
// permissions go back, so a signing build leaves no trace in the tree.
func patchKeystore(path, keystore, alias string) func() {
	orig, err := os.ReadFile(path)
	if err != nil {
		fatalf("read %s: %v", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		fatalf("stat %s: %v", path, err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(orig, &cfg); err != nil {
		fatalf("parse %s: %v", path, err)
	}
	android, _ := cfg["android"].(map[string]any)
	if android == nil {
		android = map[string]any{}
	}
	android["keystore"] = keystore
	android["keyAlias"] = alias
	cfg["android"] = android
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		fatalf("encode %s: %v", path, err)
	}
	if err := os.WriteFile(path, out, info.Mode().Perm()); err != nil {
		fatalf("write %s: %v", path, err)
	}
	return func() {
		if err := os.WriteFile(path, orig, info.Mode().Perm()); err != nil {
			fmt.Fprintf(os.Stderr, "android: restoring %s: %v\n", path, err)
		}
	}
}

func main() {
	platforms := flag.String("platform", "android/arm64", "comma-separated mygo platforms to build")
	keystore := flag.String("keystore", os.Getenv("OPENBAR_KEYSTORE"), "the upload keystore to sign with; empty builds debug-signed")
	alias := flag.String("alias", envOr("ANDROID_KEY_ALIAS", "openbar"), "the keystore's key alias")
	flag.Parse()

	workDir, config := findWork()
	var extraEnv []string
	if ks := strings.TrimSpace(*keystore); ks != "" {
		abs, err := filepath.Abs(ks)
		if err != nil {
			fatalf("keystore: %v", err)
		}
		if _, err := os.Stat(abs); err != nil {
			fatalf("keystore %s: %v", abs, err)
		}
		storePass := os.Getenv("MYGO_ANDROID_KEYSTORE_PASSWORD")
		if storePass == "" {
			fatalf("a release build needs the keystore's password in MYGO_ANDROID_KEYSTORE_PASSWORD")
		}
		restore := patchKeystore(config, abs, *alias)
		defer restore()
		extraEnv = append(extraEnv,
			"MYGO_ANDROID_KEYSTORE_PASSWORD="+storePass,
			"MYGO_ANDROID_KEY_PASSWORD="+envOr("MYGO_ANDROID_KEY_PASSWORD", storePass),
		)
	}

	kind := "debug key"
	if strings.TrimSpace(*keystore) != "" {
		kind = "signed"
	}
	mygoBin, _ := exec.LookPath("mygo")
	for _, platform := range splitNonEmpty(*platforms) {
		fmt.Printf("building %s (%s)…\n", platform, kind)
		var err error
		if mygoBin != "" {
			err = runCmd(workDir, extraEnv, mygoBin, "build", "-platform", platform)
		} else {
			err = runCmd(workDir, extraEnv, "go", "run", "github.com/egoist/mygo/cmd/mygo@"+mygoCLIVersion, "build", "-platform", platform)
		}
		if err != nil {
			fatalf("mygo build %s: %v", platform, err)
		}
	}
	fmt.Println("done")
}
