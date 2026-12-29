package ui

// То из macOS, чего не делает Fyne.
//
// Значок в Dock не нужен, программа живёт в строке меню. Но GLFW при старте сам включает обычный
// режим с Dock, что бы ни стояло в Info.plist, поэтому после запуска переключаемся обратно; окно из
// такого режима само вперёд не выходит, его надо активировать.
//
// macOS не показывает баннер активного приложения, пока оно само об этом не попросит (а Fyne не
// просит): уведомление молча уходит в центр уведомлений.

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework UserNotifications
#import <Cocoa/Cocoa.h>
#import <UserNotifications/UserNotifications.h>

@interface V2PPresenter : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation V2PPresenter
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler {
    completionHandler(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList);
}
@end

static V2PPresenter *presenter;

static void v2pHideDock(void) {
    if ([[NSBundle mainBundle] bundleIdentifier] == nil) return;
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
        [NSApp activateIgnoringOtherApps:YES];
    });
}

static void v2pActivate(void) {
    dispatch_async(dispatch_get_main_queue(), ^{ [NSApp activateIgnoringOtherApps:YES]; });
}

static void v2pShowBanners(void) {
    // у программы без пакета .app центра уведомлений нет
    if ([[NSBundle mainBundle] bundleIdentifier] == nil) return;
    presenter = [V2PPresenter new];
    [UNUserNotificationCenter currentNotificationCenter].delegate = presenter;
}
*/
import "C"

func showBanners() { C.v2pShowBanners() }
func hideDock()    { C.v2pHideDock() }
func activate()    { C.v2pActivate() }
