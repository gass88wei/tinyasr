package main

/*
#include <stdlib.h>
*/
import "C"

//export tinyasrGoFileDropped
func tinyasrGoFileDropped(path *C.char) {
	goFileDropped(C.GoString(path))
}

//export tinyasrGoDragHover
func tinyasrGoDragHover(on C.int) {
	if on != 0 {
		pageEval("window.tinyasrDragHover&&window.tinyasrDragHover(true)")
	} else {
		pageEval("window.tinyasrDragHover&&window.tinyasrDragHover(false)")
	}
}
