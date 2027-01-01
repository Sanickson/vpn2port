package ui

// Окно запускает фон, а не пользователь: само на передний план оно не выходит, его надо
// активировать. Фон при этом передаёт ему право на это (internal/agent).

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static void v2pActivate(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp activateIgnoringOtherApps:YES];
    });
}
*/
import "C"

func activate() { C.v2pActivate() }
