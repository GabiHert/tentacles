#ifndef TENTACLES_NATIVE_H
#define TENTACLES_NATIVE_H

void nativeStartNotifications(const char *buttons);
void nativeAskNotifications(void);
void nativeNotify(const char *ident, const char *title, const char *body, const char *button, const char *payload);
int nativeNotificationsBlocked(void);
char *nativeBundleID(void);
int nativeLoginItem(void);
char *nativeSetLoginItem(int on);
void nativeCopy(const char *text);
void nativeOpenURL(const char *url);
void nativeReveal(const char *path);

#endif
