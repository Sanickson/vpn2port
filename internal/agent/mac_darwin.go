package agent

// То из macOS, что нужно фону: уведомления, передача переднего плана процессу окна, повторное
// открытие программы (щелчок по значку в Dock или Finder) и запуск при входе из настроек системы.

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework UserNotifications
#import <Cocoa/Cocoa.h>
#import <UserNotifications/UserNotifications.h>
#include <stdlib.h>

extern void v2pReopen(void);

static BOOL atLogin;

@interface V2PAgent : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation V2PAgent
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler {
    completionHandler(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList);
}
- (void)launched:(NSNotification *)n {
    NSAppleEventDescriptor *e = [[NSAppleEventManager sharedAppleEventManager] currentAppleEvent];
    atLogin = [e eventID] == kAEOpenApplication &&
        [[e paramDescriptorForKeyword:keyAEPropData] enumCodeValue] == keyAELaunchedAsLogInItem;
    [[NSAppleEventManager sharedAppleEventManager] setEventHandler:self andSelector:@selector(reopen:reply:)
        forEventClass:kCoreEventClass andEventID:kAEReopenApplication];
}
- (void)reopen:(NSAppleEventDescriptor *)event reply:(NSAppleEventDescriptor *)reply {
    v2pReopen();
}
@end

static V2PAgent *agent;

static void v2pPrepare(void) {
    agent = [V2PAgent new];
    [[NSNotificationCenter defaultCenter] addObserver:agent selector:@selector(launched:)
        name:NSApplicationDidFinishLaunchingNotification object:nil];
    // у программы без пакета .app центра уведомлений нет
    if ([[NSBundle mainBundle] bundleIdentifier] != nil)
        [UNUserNotificationCenter currentNotificationCenter].delegate = agent;
}

static int v2pAtLogin(void) { return atLogin; }

static void v2pYield(int pid) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSRunningApplication *window = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
        if (window == nil) return;
        [NSApp activateIgnoringOtherApps:YES];
        if (@available(macOS 14.0, *)) { [NSApp yieldActivationToApplication:window]; }
        [window activateWithOptions:NSApplicationActivateAllWindows];
    });
}

// С macOS 27 система прячет картинки у пунктов меню, пока не сказано иное. Меню принадлежит трею:
// берём его у делегата. Свойство ставим по имени: старые SDK его не знают.
static void v2pShowImages(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        @try {
            NSMenu *menu = [(id)[NSApp delegate] valueForKey:@"menu"];
            for (NSMenuItem *item in menu.itemArray) {
                if ([item respondsToSelector:NSSelectorFromString(@"setPreferredImageVisibility:")])
                    [item setValue:@1 forKey:@"preferredImageVisibility"]; // visible
            }
        } @catch (NSException *e) {
            NSLog(@"vpn2port: картинки меню: %@", e);
        }
    });
}

static void v2pNotify(char *cTitle, char *cBody) {
    NSString *title = [NSString stringWithUTF8String:cTitle];
    NSString *body = [NSString stringWithUTF8String:cBody];
    free(cTitle);
    free(cBody);
    if ([[NSBundle mainBundle] bundleIdentifier] == nil) return;
    UNUserNotificationCenter *center = [UNUserNotificationCenter currentNotificationCenter];
    [center requestAuthorizationWithOptions:UNAuthorizationOptionAlert
        completionHandler:^(BOOL granted, NSError *error) {
            if (!granted) return;
            UNMutableNotificationContent *content = [UNMutableNotificationContent new];
            content.title = title;
            content.body = body;
            [center addNotificationRequest:[UNNotificationRequest
                requestWithIdentifier:[[NSUUID UUID] UUIDString] content:content trigger:nil]
                withCompletionHandler:nil];
        }];
}
*/
import "C"

var reopen func()

// prepare вызывается до цикла трея; show открывает окно при повторном открытии программы.
func prepare(show func()) {
	reopen = show
	C.v2pPrepare()
}

func launchedAtLogin() bool { return C.v2pAtLogin() != 0 }
func yield(pid int)         { C.v2pYield(C.int(pid)) }
func showMenuImages()       { C.v2pShowImages() }
func send(title, text string) {
	C.v2pNotify(C.CString(title), C.CString(text))
}
