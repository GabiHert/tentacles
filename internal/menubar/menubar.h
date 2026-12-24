#ifndef TENTACLES_MENUBAR_H
#define TENTACLES_MENUBAR_H

void mbInstall(void);
void mbStart(const char *popoverURL, int width, int height);
void mbSetIcon(int dimmed, int dot, int count, const char *label);
void mbShowWindow(int width, int height);
void mbHideWindow(void);
void mbTogglePopover(void);
void mbHidePopover(void);
void mbSetPopoverHeight(int height);
int mbWindowVisible(void);
int mbPopoverVisible(void);
int mbInDock(void);
void mbSnapshot(const char *prefix);
void mbClickIcon(void);

#endif
