// Package local is playing without the family hub, for trying the game out: the people come from LOCAL_PEOPLE and
// whoever opens the page picks one, with no PIN. Anybody can pick a parent, so this is not for a NAS the children can
// reach: it has to be asked for with LOCAL_MODE=1, and a missing HUB_URL alone lets nobody in (local.py).
package local

import (
	"os"
	"strings"

	"github.com/frankandreas/brightville/backend-go/internal/config"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

// Enabled is LOCAL_MODE=1.
func Enabled() bool { return config.LocalEnabled() }

const defaultPeople = "Kind:CHILD,Eltern:PARENT"

var colors = []string{"#ff9a3c", "#4f8fe8", "#4bd37b", "#e86fb0", "#a58bf0", "#f2c230"}

// Person is someone of LOCAL_PEOPLE. The JSON is what /api/me lists.
type Person struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	Color string `json:"color"`
}

// People are the people of LOCAL_PEOPLE ("Name:ROLE,..."), numbered from 1 in the order given. Entries without a name or
// with an unknown role are left out.
func People() []Person {
	list := os.Getenv("LOCAL_PEOPLE")
	if list == "" {
		list = defaultPeople
	}
	found := []Person{}
	for _, entry := range strings.Split(list, ",") {
		name, role, _ := strings.Cut(entry, ":")
		name, role = pytext.Strip(name), strings.ToUpper(pytext.Strip(role))
		if name != "" && (role == "CHILD" || role == "PARENT") {
			number := len(found) + 1
			found = append(found, Person{number, name, role, colors[(number-1)%len(colors)]})
		}
	}
	return found
}
