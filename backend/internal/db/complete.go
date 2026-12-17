package db

/*
#include <stdlib.h>

// SQLite's own test for a complete statement: the library is compiled into the go-sqlite3 package
extern int sqlite3_complete(const char *sql);
*/
import "C"

import "unsafe"

// complete asks SQLite whether the text ends a statement (sqlite3.complete_statement in Python): a `;` inside a string,
// a comment or a trigger's body doesn't.
func complete(text string) bool {
	c := C.CString(text)
	defer C.free(unsafe.Pointer(c))
	return C.sqlite3_complete(c) != 0
}
