package netrc

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

// Credentials are the login and password for a host.
type Credentials struct {
	Login    string
	Password string
}

// Netrc holds the credentials read from a netrc file.
type Netrc struct {
	hostToCredentials  map[string]Credentials
	defaultCredentials *Credentials
}

// ParseFile reads the netrc file at path. A missing file has no credentials.
func ParseFile(path string) (n Netrc, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Parse(strings.NewReader(""))
	}
	if err != nil {
		return n, fmt.Errorf("failed to open netrc file: %w", err)
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads the machine, default, login, and password entries of a netrc file. Macro definitions are skipped.
func Parse(r io.Reader) (n Netrc, err error) {
	n.hostToCredentials = make(map[string]Credentials)
	var host string
	var isDefault, inMacro bool
	var credentials Credentials
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		if inMacro {
			inMacro = strings.TrimSpace(scanner.Text()) != ""
			continue
		}
		tokens := strings.Fields(scanner.Text())
		for i := 0; i < len(tokens); i++ {
			switch tokens[i] {
			case "machine", "default":
				n.addEntry(host, isDefault, credentials)
				host, isDefault, credentials = "", tokens[i] == "default", Credentials{}
				if tokens[i] == "machine" {
					i++
					if i >= len(tokens) {
						return n, fmt.Errorf("machine without a host name")
					}
					host = tokens[i]
				}
			case "login", "password", "account":
				if i+1 >= len(tokens) {
					return n, fmt.Errorf("%s without a value", tokens[i])
				}
				switch tokens[i] {
				case "login":
					credentials.Login = tokens[i+1]
				case "password":
					credentials.Password = tokens[i+1]
				}
				i++
			case "macdef":
				inMacro = true
				i = len(tokens)
			}
		}
	}
	if err = scanner.Err(); err != nil {
		return n, fmt.Errorf("failed to read netrc file: %w", err)
	}
	n.addEntry(host, isDefault, credentials)
	return n, nil
}

func (n *Netrc) addEntry(host string, isDefault bool, credentials Credentials) {
	if isDefault {
		n.defaultCredentials = &credentials
		return
	}
	if host == "" {
		return
	}
	if _, exists := n.hostToCredentials[host]; exists {
		return
	}
	n.hostToCredentials[host] = credentials
}

// FindCredentials returns the credentials of the first machine entry for host, or the default entry.
func (n Netrc) FindCredentials(host string) (credentials Credentials, ok bool) {
	credentials, ok = n.hostToCredentials[host]
	if ok {
		return credentials, true
	}
	if n.defaultCredentials != nil {
		return *n.defaultCredentials, true
	}
	return credentials, false
}
