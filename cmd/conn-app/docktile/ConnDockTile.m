// The Dock loads several copies' plug-ins into one process: build-app.sh names the class apart.
#import <Cocoa/Cocoa.h>

#include "../dockicon_darwin.h"

#ifndef CONN_DOCKTILE_CLASS
#error "CONN_DOCKTILE_CLASS names the plug-in's class; scripts/build-app.sh sets it"
#endif

@interface CONN_DOCKTILE_CLASS : NSObject <NSDockTilePlugIn>
@property(strong) NSDockTile *tile;
@property(copy) NSString *appIdentifier;
@end

@implementation CONN_DOCKTILE_CLASS

// Conn.app/Contents/PlugIns/ConnDockTile.docktileplugin is three folders down.
static NSString *appIdentifierOf(NSBundle *plugin) {
	NSString *app = plugin.bundlePath.stringByDeletingLastPathComponent
		.stringByDeletingLastPathComponent.stringByDeletingLastPathComponent;

	return [NSBundle bundleWithPath:app].bundleIdentifier;
}

// The Dock hands the plug-in the app's tile when it loads it, and nil when the app leaves the Dock.
- (void)setDockTile:(NSDockTile *)dockTile {
	NSDistributedNotificationCenter *center = NSDistributedNotificationCenter.defaultCenter;
	[center removeObserver:self];
	self.tile = dockTile;
	if (dockTile == nil) {
		return;
	}

	self.appIdentifier = appIdentifierOf([NSBundle bundleForClass:self.class]);
	if (self.appIdentifier.length == 0) {
		return;
	}

	[center addObserver:self
		selector:@selector(iconChanged:)
		name:connDockIconChanged(self.appIdentifier)
		object:nil
		suspensionBehavior:NSNotificationSuspensionBehaviorDeliverImmediately];
	[self draw];
}

- (void)iconChanged:(NSNotification *)notification {
	[self draw];
}

- (void)draw {
	NSString *path = connDockIconPath(self.appIdentifier);
	NSImage *image = path == nil ? nil : [[NSImage alloc] initWithContentsOfFile:path];
	if (image == nil) {
		self.tile.contentView = nil;
	} else {
		NSImageView *view = [NSImageView imageViewWithImage:image];
		view.imageScaling = NSImageScaleProportionallyUpOrDown;
		self.tile.contentView = view;
	}

	[self.tile display];
}

- (void)dealloc {
	[NSDistributedNotificationCenter.defaultCenter removeObserver:self];
}

@end
