// panel.m — Per-city weather card view for the native macOS WeatherWidget UI.
//
// WWCityCardView is a plain NSView with a rounded CALayer, a day/night
// background image layer, and a dark overlay.  All child widgets are laid out
// using a single root NSStackView with Auto Layout so AppKit handles the
// measurement passes without conflicts.
//
// Layout (enhanced / default view):
//
//   ┌─────────────────────────────────────────────────────────┐
//   │  📍 City, Region                                        │
//   │  ┌──────────┬───────────────────────────────────────┐  │
//   │  │  [icon]  │  HH:MM:SS   💧Humid  💨Wind  🌬Gust  │  │
//   │  │  18°C    │  Mon Jan 2  💧Dew    🌡Press  ☀UV    │  │
//   │  │  Cloudy  │                                       │  │
//   │  └──────────┴───────────────────────────────────────┘  │
//   │  [AQI] ·········· [CO] [NO] [NO₂] [O₃] [SO₂] ...     │
//   │  ⚠ Fetch error  (hidden when ok)                       │
//   └─────────────────────────────────────────────────────────┘

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>

// ── Helpers ───────────────────────────────────────────────────────────────────

static const CGFloat kCardRadius = 16.0;
static const int kPollSlots = 8;    // CO NO NO2 O3 SO2 NH3 PM2.5 PM10

// Enhanced card width gives sufficient buffer gap past the metrics grid on the right.
static const CGFloat kEnhancedCardW = 560;
static const CGFloat kSimpleCardW   = 178;
static const CGFloat kHealthCardW   = 580;
static const CGFloat kCardGap       = 8;
static const CGFloat kCardPad       = 10;

typedef NS_ENUM(NSInteger, WWViewMode) {
    WWViewModeEnhanced = 0,
    WWViewModeSimple   = 1,
    WWViewModeHealth   = 2,
};

// Field-visibility bitmask (must match bridge.go DFxxx constants).
typedef NS_OPTIONS(unsigned int, DFMask) {
    DFCity     = 1u << 0,  DFIcon     = 1u << 1,
    DFTemp     = 1u << 2,  DFDesc     = 1u << 3,
    DFHumidity = 1u << 4,  DFWind     = 1u << 5,
    DFTime     = 1u << 6,  DFDate     = 1u << 7,
    DFWindGust = 1u << 8,  DFDewPoint = 1u << 9,
    DFPressure = 1u << 10, DFUVIndex  = 1u << 11,
};

// run_on_main — execute block on main thread without deadlocking.
#define run_on_main(blk) \
    do { \
        if ([NSThread isMainThread]) { blk(); } \
        else { dispatch_sync(dispatch_get_main_queue(), blk); } \
    } while(0)

static NSTextField *lbl(NSString *text, CGFloat size, BOOL bold) {
    NSTextField *f = [NSTextField labelWithString:text];
    f.textColor = [NSColor whiteColor];
    f.font = bold ? [NSFont boldSystemFontOfSize:size] : [NSFont systemFontOfSize:size];
    f.translatesAutoresizingMaskIntoConstraints = NO;
    f.lineBreakMode = NSLineBreakByTruncatingTail;
    f.drawsBackground = NO;
    f.bordered = NO;
    f.selectable = NO;
    return f;
}

// Feels-like blue (#00BFFF), shared by the feels-like label/pill and the
// Simple-view forecast title.
static NSColor *wwFeelsBlue(void) {
    return [NSColor colorWithRed:0.0 green:191.0/255.0 blue:1.0 alpha:1.0];
}
static NSTextField *subLbl(NSString *text, CGFloat size) {
    NSTextField *f = lbl(text, size, NO);
    f.textColor = [NSColor colorWithWhite:0.80 alpha:1.0];
    return f;
}

@interface WWVerticalLabel : NSView
@property (nonatomic, copy) NSString *text;
@property (nonatomic, strong) NSColor *textColor;
@property (nonatomic) CGFloat fontSize;
@end

@implementation WWVerticalLabel

- (instancetype)initWithText:(NSString *)text color:(NSColor *)color size:(CGFloat)size {
    self = [super initWithFrame:NSZeroRect];
    if (!self) return nil;
    _text = [text copy];
    _textColor = [color retain];
    _fontSize = size;
    self.translatesAutoresizingMaskIntoConstraints = NO;
    return self;
}

- (NSSize)intrinsicContentSize {
    NSFont *font = [NSFont boldSystemFontOfSize:_fontSize];
    CGFloat lineHeight = font.ascender - font.descender + font.leading;
    // Grow for long translations (e.g. Polish "Odczuwalna") so the rotated
    // text doesn't overlap the value below; shorter labels keep 48pt.
    CGFloat textWidth = ceil([_text sizeWithAttributes:@{ NSFontAttributeName: font }].width);
    return NSMakeSize(lineHeight, MAX(48, textWidth + 2));
}

- (void)setText:(NSString *)text {
    if (_text == text || [_text isEqualToString:text]) return;
    [_text release];
    _text = [text copy];
    [self invalidateIntrinsicContentSize];
    [self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)rect {
    NSFont *font = [NSFont boldSystemFontOfSize:_fontSize];
    NSDictionary *attrs = @{ NSFontAttributeName: font, NSForegroundColorAttributeName: _textColor };
    NSSize textSize = [_text sizeWithAttributes:attrs];
    CGContextRef context = NSGraphicsContext.currentContext.CGContext;
    CGContextSaveGState(context);
    CGContextTranslateCTM(context, NSMidX(self.bounds), NSMidY(self.bounds));
    CGContextRotateCTM(context, M_PI / 2.0);
    [_text drawAtPoint:NSMakePoint(-textSize.width / 2.0, -textSize.height / 2.0)
        withAttributes:attrs];
    CGContextRestoreGState(context);
}

- (void)dealloc {
    [_text release];
    [_textColor release];
    [super dealloc];
}

@end

// simpleIconLineImage caches loaded air-quality icons by path so repeated
// updates don't re-decode PNGs from disk each second.
static NSImage *simpleIconLineImage(NSString *iconPath) {
    if (iconPath.length == 0) return nil;
    // NOTE: this file compiles under MANUAL reference counting (no ARC). A
    // static that holds an autoreleased object becomes a DANGLING pointer once
    // the autorelease pool drains — the next access crashes (previously:
    // "objectForKeyedSubscript: sent to NSConcreteAttributedString" as the freed
    // dictionary slot got reused). So the cache must be explicitly retained, and
    // images stored in it are owned by the dictionary's retain.
    static NSMutableDictionary<NSString *, NSImage *> *cache = nil;
    static dispatch_once_t once;
    dispatch_once(&once, ^{ cache = [[NSMutableDictionary alloc] init]; });
    NSImage *img = [cache objectForKey:iconPath];
    if (!img) {
        img = [[[NSImage alloc] initWithContentsOfFile:iconPath] autorelease];
        if (img) [cache setObject:img forKey:iconPath]; // dict retains img
    }
    return img;
}

// simpleLineAttr builds an attributed string that renders an inline icon
// (from iconPath) followed by text, so the simple-view pollution lines match
// the GTK simple view (icon + value) instead of plain text. When iconPath is
// empty it returns a plain-text attributed string. lineSize sets the icon box
// so it scales with the conditions font size.
static NSAttributedString *simpleLineAttr(NSString *iconPath, NSString *text, CGFloat lineSize) {
    NSFont *font = [NSFont systemFontOfSize:lineSize > 0 ? lineSize : 10];
    NSColor *color = [NSColor colorWithWhite:0.80 alpha:1.0];
    NSDictionary *textAttrs = @{ NSFontAttributeName: font,
                                 NSForegroundColorAttributeName: color };

    NSImage *icon = simpleIconLineImage(iconPath);
    if (!icon) {
        // Autoreleased (MRC): the caller assigns into attributedStringValue,
        // which takes its own retain.
        return [[[NSAttributedString alloc] initWithString:text
                                                attributes:textAttrs] autorelease];
    }

    // Icon box a little taller than the text so it reads as an inline glyph.
    CGFloat box = (lineSize > 0 ? lineSize : 10) + 6;
    NSTextAttachment *att = [[[NSTextAttachment alloc] init] autorelease];
    att.image = icon;
    // Center the icon vertically against the text baseline.
    att.bounds = CGRectMake(0, (font.capHeight - box) / 2.0, box, box);

    NSMutableAttributedString *out = [[[NSMutableAttributedString alloc] init] autorelease];
    [out appendAttributedString:[NSAttributedString attributedStringWithAttachment:att]];
    NSAttributedString *tail = [[[NSAttributedString alloc]
        initWithString:[NSString stringWithFormat:@" %@", text]
            attributes:textAttrs] autorelease];
    [out appendAttributedString:tail];
    return out;
}

// ── Metric tile ───────────────────────────────────────────────────────────────

@interface WWMetricTile : NSView {
    NSStackView *_stack;
}
@property (nonatomic, strong) NSTextField *emojiLbl;
@property (nonatomic, strong) NSTextField *nameLbl;
@property (nonatomic, strong) NSTextField *valueLbl;
@end

@implementation WWMetricTile

- (instancetype)initWithEmoji:(NSString *)emoji name:(NSString *)name {
    self = [super initWithFrame:NSZeroRect];
    if (!self) return nil;
    self.translatesAutoresizingMaskIntoConstraints = NO;
    self.wantsLayer = YES;
    self.layer.cornerRadius = 7;
    self.layer.borderWidth  = 0.5;
    self.layer.borderColor  = [NSColor colorWithWhite:1 alpha:0.18].CGColor;
    self.layer.backgroundColor = [NSColor colorWithWhite:1 alpha:0.06].CGColor;

    _emojiLbl = lbl(emoji, 11, NO);
    _nameLbl  = subLbl(name, 9);
    _nameLbl.alignment = NSTextAlignmentCenter;
    _valueLbl = lbl(@"--",   11, YES);
    _valueLbl.alignment = NSTextAlignmentCenter;

    // Header row: emoji + name (horizontally centered)
    NSStackView *header = [NSStackView stackViewWithViews:@[_emojiLbl, _nameLbl]];
    header.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    header.spacing = 3;
    header.alignment = NSLayoutAttributeCenterY;
    header.translatesAutoresizingMaskIntoConstraints = NO;

    _stack = [NSStackView stackViewWithViews:@[header, _valueLbl]];
    _stack.orientation = NSUserInterfaceLayoutOrientationVertical;
    _stack.spacing = 2;
    _stack.alignment = NSLayoutAttributeCenterX;
    _stack.translatesAutoresizingMaskIntoConstraints = NO;
    [self addSubview:_stack];

    [NSLayoutConstraint activateConstraints:@[
        [self.heightAnchor constraintEqualToConstant:54],
        [_stack.centerXAnchor  constraintEqualToAnchor:self.centerXAnchor],
        [_stack.centerYAnchor  constraintEqualToAnchor:self.centerYAnchor],
        [_stack.leadingAnchor  constraintGreaterThanOrEqualToAnchor:self.leadingAnchor constant:2],
        [_stack.trailingAnchor constraintLessThanOrEqualToAnchor:self.trailingAnchor constant:-2],
    ]];
    return self;
}

- (NSSize)intrinsicContentSize {
    return NSMakeSize(104, 54);
}

@end

// ── Air-quality tile ──────────────────────────────────────────────────────────

@interface WWAirTile : NSView
@property (nonatomic, strong) NSImageView *iconView;
@property (nonatomic, strong) NSTextField *nameLbl;
@property (nonatomic, strong) NSTextField *valueLbl;
@end

@implementation WWAirTile

- (instancetype)initWithName:(NSString *)name {
    self = [super initWithFrame:NSZeroRect];
    if (!self) return nil;
    self.translatesAutoresizingMaskIntoConstraints = NO;
    self.wantsLayer = YES;

    _iconView = [[NSImageView alloc] init];
    _iconView.translatesAutoresizingMaskIntoConstraints = NO;
    _iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
    [_iconView setContentHuggingPriority:NSLayoutPriorityRequired
                          forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_iconView setContentHuggingPriority:NSLayoutPriorityRequired
                          forOrientation:NSLayoutConstraintOrientationVertical];

    _nameLbl  = subLbl(name, 9);
    _nameLbl.alignment = NSTextAlignmentCenter;
    // Localized pollutant names (e.g. "Carbon Monoxide", "一氧化碳") can be
    // much longer than the chemical abbreviations, so let the name wrap onto
    // up to two centred lines (mirrors the GTK air-tile word-wrap) instead of
    // widening the tile and pushing the air row off the card.
    _nameLbl.usesSingleLineMode = NO;
    _nameLbl.cell.wraps = YES;
    _nameLbl.lineBreakMode = NSLineBreakByWordWrapping;
    _nameLbl.maximumNumberOfLines = 2;
    _nameLbl.preferredMaxLayoutWidth = 72;
    [_nameLbl setContentHuggingPriority:NSLayoutPriorityRequired
                         forOrientation:NSLayoutConstraintOrientationVertical];
    [_nameLbl setContentCompressionResistancePriority:NSLayoutPriorityRequired
                                       forOrientation:NSLayoutConstraintOrientationVertical];
    _valueLbl = lbl(@"", 10, YES);
    _valueLbl.alignment = NSTextAlignmentCenter;
    [_valueLbl setContentHuggingPriority:NSLayoutPriorityRequired
                          forOrientation:NSLayoutConstraintOrientationVertical];
    [_valueLbl setContentCompressionResistancePriority:NSLayoutPriorityRequired
                                        forOrientation:NSLayoutConstraintOrientationVertical];

    NSStackView *stack = [NSStackView stackViewWithViews:@[_iconView, _nameLbl]];
    stack.orientation = NSUserInterfaceLayoutOrientationVertical;
    stack.spacing = 2;
    stack.alignment = NSLayoutAttributeCenterX;
    stack.translatesAutoresizingMaskIntoConstraints = NO;
    [self addSubview:stack];
    [self addSubview:_valueLbl];

    [NSLayoutConstraint activateConstraints:@[
        [_iconView.widthAnchor  constraintEqualToConstant:26],
        [_iconView.heightAnchor constraintEqualToConstant:26],
        [stack.leadingAnchor      constraintEqualToAnchor:self.leadingAnchor  constant:2],
        [stack.trailingAnchor     constraintEqualToAnchor:self.trailingAnchor constant:-2],
        [stack.topAnchor          constraintEqualToAnchor:self.topAnchor      constant:0],
        [_valueLbl.topAnchor      constraintGreaterThanOrEqualToAnchor:stack.bottomAnchor constant:2],
        [_valueLbl.leadingAnchor  constraintEqualToAnchor:self.leadingAnchor  constant:2],
        [_valueLbl.trailingAnchor constraintEqualToAnchor:self.trailingAnchor constant:-2],
        [_valueLbl.bottomAnchor   constraintEqualToAnchor:self.bottomAnchor   constant:-2],
    ]];
    return self;
}

@end

// ── Feels Like Pill ──────────────────────────────────────────────────────────

@interface WWFeelsPillView : NSView
@property (nonatomic, strong) NSImageView *iconView;
@property (nonatomic, strong) NSTextField *label;
@end

@implementation WWFeelsPillView

- (instancetype)init {
    self = [super initWithFrame:NSZeroRect];
    if (!self) return nil;
    self.translatesAutoresizingMaskIntoConstraints = NO;
    self.wantsLayer = YES;
    self.layer.masksToBounds = YES;
    self.layer.cornerRadius = 10;
    self.layer.borderWidth = 1.0;
    self.layer.borderColor = [NSColor colorWithRed:0.0 green:191.0/255.0 blue:1.0 alpha:1.0].CGColor;
    self.layer.backgroundColor = [NSColor colorWithRed:0.0 green:191.0/255.0 blue:1.0 alpha:0.18].CGColor;

    _iconView = [[NSImageView alloc] init];
    _iconView.translatesAutoresizingMaskIntoConstraints = NO;
    _iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
    [_iconView setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_iconView setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationVertical];

    _label = [lbl(@"", 11, YES) retain];
    _label.textColor = wwFeelsBlue();
    _label.alignment = NSTextAlignmentCenter;
    [_label setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];

    NSStackView *stack = [NSStackView stackViewWithViews:@[_iconView, _label]];
    stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    stack.alignment = NSLayoutAttributeCenterY;
    stack.spacing = 3;
    stack.translatesAutoresizingMaskIntoConstraints = NO;
    [self addSubview:stack];

    [NSLayoutConstraint activateConstraints:@[
        [_iconView.widthAnchor constraintEqualToConstant:9],
        [_iconView.heightAnchor constraintEqualToConstant:17],
        [stack.leadingAnchor constraintEqualToAnchor:self.leadingAnchor constant:6],
        [stack.trailingAnchor constraintEqualToAnchor:self.trailingAnchor constant:-6],
        [stack.topAnchor constraintEqualToAnchor:self.topAnchor constant:1],
        [stack.bottomAnchor constraintEqualToAnchor:self.bottomAnchor constant:-1],
    ]];
    return self;
}

- (void)layout {
    [super layout];
    self.layer.cornerRadius = self.bounds.size.height / 2.0;
}

- (void)dealloc {
    [_iconView release];
    [_label release];
    [super dealloc];
}

@end

// ── Pollution Info Ticker (Enhanced View header) ─────────────────────────────

@interface WWTickerView : NSView {
    NSArray<NSDictionary *> *_rawItems;
    NSMutableArray<NSAttributedString *> *_attrItems;
    NSString *_lastJSON;
    NSInteger _currentIndex;
    NSInteger _staggerIndex;
    CGFloat _offsetX;
    CGFloat _fontSize;
    NSTimer *_timer;
}
- (void)updateWithJSON:(NSString *)json;
- (void)setTickerFontSize:(CGFloat)size;
- (void)stopScrolling;
@end

static NSInteger s_tickerStaggerCounter = 0;

static NSColor *wwStatusColorForLevel(int level) {
    switch (level) {
        case 1: return [NSColor colorWithRed:0.204 green:0.827 blue:0.600 alpha:1.0]; // #34D399 Good
        case 2: return [NSColor colorWithRed:0.984 green:0.749 blue:0.141 alpha:1.0]; // #FBBF24 Fair
        case 3: return [NSColor colorWithRed:0.984 green:0.573 blue:0.235 alpha:1.0]; // #FB923C Moderate
        case 4: return [NSColor colorWithRed:0.973 green:0.443 blue:0.443 alpha:1.0]; // #F87171 Poor
        default: return [NSColor colorWithRed:0.753 green:0.518 blue:0.988 alpha:1.0]; // #C084FC Very Poor
    }
}

@implementation WWTickerView

- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (!self) return nil;
    self.translatesAutoresizingMaskIntoConstraints = NO;
    self.wantsLayer = YES;
    self.layer.masksToBounds = YES;
    _fontSize = 11.0;
    _staggerIndex = s_tickerStaggerCounter++;
    _attrItems = [[NSMutableArray alloc] init];
    [self setContentHuggingPriority:NSLayoutPriorityDefaultLow
                     forOrientation:NSLayoutConstraintOrientationHorizontal];
    [self setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow
                                   forOrientation:NSLayoutConstraintOrientationHorizontal];
    [self.heightAnchor constraintGreaterThanOrEqualToConstant:18].active = YES;
    return self;
}

- (NSSize)intrinsicContentSize {
    return NSMakeSize(NSViewNoIntrinsicMetric, 18);
}

- (void)rebuildAttributedItems {
    [_attrItems removeAllObjects];
    if (!_rawItems || _rawItems.count == 0) return;

    CGFloat sz = _fontSize > 0 ? _fontSize : 11.0;
    NSFont *boldFont = [NSFont boldSystemFontOfSize:sz];
    NSFont *regFont  = [NSFont systemFontOfSize:sz];
    NSColor *cyanColor = [NSColor colorWithRed:0.0 green:191.0/255.0 blue:1.0 alpha:1.0];
    NSColor *whiteColor = [NSColor whiteColor];

    for (NSDictionary *item in _rawItems) {
        NSString *symbol      = item[@"symbol"]      ?: @"";
        NSString *fullName    = item[@"fullName"]    ?: @"";
        NSString *statusText  = item[@"statusText"]  ?: @"";
        int statusLevel       = [item[@"statusLevel"] intValue];
        NSString *sourcesText = item[@"sourcesText"] ?: @"";

        NSMutableAttributedString *line = [[[NSMutableAttributedString alloc] init] autorelease];

        NSString *headerStr = @"";
        if (symbol.length > 0 && fullName.length > 0 && ![fullName isEqualToString:symbol]) {
            headerStr = [NSString stringWithFormat:@"%@ (%@): ", symbol, fullName];
        } else if (symbol.length > 0) {
            headerStr = [NSString stringWithFormat:@"%@: ", symbol];
        } else if (fullName.length > 0) {
            headerStr = [NSString stringWithFormat:@"%@: ", fullName];
        }
        if (headerStr.length > 0) {
            [line appendAttributedString:[[[NSAttributedString alloc]
                initWithString:headerStr
                    attributes:@{ NSFontAttributeName: boldFont,
                                  NSForegroundColorAttributeName: whiteColor }] autorelease]];
        }

        if (statusText.length > 0) {
            NSColor *statusColor = wwStatusColorForLevel(statusLevel);
            [line appendAttributedString:[[[NSAttributedString alloc]
                initWithString:statusText
                    attributes:@{ NSFontAttributeName: boldFont,
                                  NSForegroundColorAttributeName: statusColor }] autorelease]];
        }

        if (sourcesText.length > 0) {
            NSString *tailStr = [NSString stringWithFormat:@" • %@", sourcesText];
            [line appendAttributedString:[[[NSAttributedString alloc]
                initWithString:tailStr
                    attributes:@{ NSFontAttributeName: regFont,
                                  NSForegroundColorAttributeName: cyanColor }] autorelease]];
        }

        [_attrItems addObject:line];
    }
}

- (void)updateWithJSON:(NSString *)json {
    NSString *norm = json ?: @"";
    if (_lastJSON && [_lastJSON isEqualToString:norm]) {
        return;
    }
    [_lastJSON release];
    _lastJSON = [norm copy];

    [_rawItems release];
    _rawItems = nil;

    if (norm.length > 0) {
        NSData *data = [norm dataUsingEncoding:NSUTF8StringEncoding];
        id parsed = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        if ([parsed isKindOfClass:[NSArray class]]) {
            _rawItems = [parsed retain];
        }
    }

    [self rebuildAttributedItems];

    if (_attrItems.count == 0) {
        [self stopScrolling];
        self.hidden = YES;
        [self setNeedsDisplay:YES];
        return;
    }

    self.hidden = NO;
    _currentIndex = _staggerIndex % (NSInteger)_attrItems.count;
    CGFloat w = self.bounds.size.width;
    _offsetX = (w > 20) ? w : 360.0;
    [self startScrolling];
    [self setNeedsDisplay:YES];
}

- (void)setTickerFontSize:(CGFloat)size {
    CGFloat target = size > 0 ? size : 11.0;
    if (fabs(_fontSize - target) < 0.1) return;
    _fontSize = target;
    [self rebuildAttributedItems];
    [self setNeedsDisplay:YES];
}

- (void)startScrolling {
    if (_timer) return;
    _timer = [[NSTimer scheduledTimerWithTimeInterval:0.033
                                               target:self
                                             selector:@selector(onTick:)
                                             userInfo:nil
                                              repeats:YES] retain];
}

- (void)stopScrolling {
    if (_timer) {
        [_timer invalidate];
        [_timer release];
        _timer = nil;
    }
}

- (void)viewDidMoveToSuperview {
    [super viewDidMoveToSuperview];
    if (!self.superview) {
        [self stopScrolling];
    } else if (_attrItems.count > 0 && !self.hidden) {
        [self startScrolling];
    }
}

- (void)onTick:(NSTimer *)timer {
    if (_attrItems.count == 0 || self.hidden) return;
    if (_currentIndex < 0 || _currentIndex >= (NSInteger)_attrItems.count) {
        _currentIndex = 0;
    }
    NSAttributedString *cur = _attrItems[_currentIndex];
    NSSize sz = [cur size];
    _offsetX -= 1.6; // ~48pt/sec at 30fps
    if (_offsetX + sz.width < -12.0) {
        _currentIndex = (_currentIndex + 1) % _attrItems.count;
        CGFloat w = self.bounds.size.width;
        _offsetX = (w > 20) ? w : 360.0;
    }
    [self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)dirtyRect {
    [super drawRect:dirtyRect];
    if (_attrItems.count == 0 || _currentIndex < 0 || _currentIndex >= (NSInteger)_attrItems.count) {
        return;
    }
    NSAttributedString *cur = _attrItems[_currentIndex];
    NSSize sz = [cur size];
    CGFloat y = floor((self.bounds.size.height - sz.height) / 2.0);
    [cur drawAtPoint:NSMakePoint(_offsetX, y)];
}

- (void)dealloc {
    [self stopScrolling];
    [_rawItems release];
    [_attrItems release];
    [_lastJSON release];
    [super dealloc];
}

@end

// ── Health & Air Quality View (Human Body Illustration + Profiles) ────────────

static NSColor *wwSeverityColor(NSInteger level, CGFloat alpha) {
    switch (level) {
        case 1:  return [NSColor colorWithRed:0.13 green:0.77 blue:0.37 alpha:alpha]; // Emerald #22C55E
        case 2:  return [NSColor colorWithRed:0.52 green:0.80 blue:0.09 alpha:alpha]; // Lime    #84CC16
        case 3:  return [NSColor colorWithRed:0.96 green:0.62 blue:0.04 alpha:alpha]; // Amber   #F59E0B
        case 4:  return [NSColor colorWithRed:0.98 green:0.45 blue:0.09 alpha:alpha]; // Orange  #F97316
        case 5:  return [NSColor colorWithRed:0.94 green:0.27 blue:0.27 alpha:alpha]; // Red     #EF4444
        default: return [NSColor colorWithRed:0.58 green:0.64 blue:0.72 alpha:alpha]; // Slate   #94A3B8
    }
}

// WWBodyImpactView draws a crisp vector human silhouette with 4 glowing
// anatomical organ zones (Brain & O2, Eyes & Airways, Lungs & Bronchi,
// Heart & Bloodstream), leader callouts showing active pollutants, and a
// physiological summary strip at the bottom.
@interface WWBodyImpactView : NSView {
    NSArray<NSDictionary *> *_zones;
    NSString *_summaryNote;
    NSInteger _overallLevel;
}
- (void)updateWithZones:(NSArray<NSDictionary *> *)zones
            summaryNote:(NSString *)summaryNote
           overallLevel:(NSInteger)overallLevel;
@end

@implementation WWBodyImpactView

- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (!self) return nil;
    self.translatesAutoresizingMaskIntoConstraints = NO;
    self.wantsLayer = YES;
    self.layer.cornerRadius = 10.0;
    self.layer.borderWidth = 0.75;
    self.layer.borderColor = [NSColor colorWithWhite:1.0 alpha:0.16].CGColor;
    self.layer.backgroundColor = [NSColor colorWithRed:0.04 green:0.07 blue:0.13 alpha:0.55].CGColor;
    _summaryNote = [@"Waiting for air quality telemetry…" copy];
    return self;
}

- (NSSize)intrinsicContentSize {
    return NSMakeSize(226, 194);
}

- (void)updateWithZones:(NSArray<NSDictionary *> *)zones
            summaryNote:(NSString *)summaryNote
           overallLevel:(NSInteger)overallLevel {
    [_zones release];
    _zones = [zones copy];
    [_summaryNote release];
    _summaryNote = [(summaryNote ?: @"") copy];
    _overallLevel = overallLevel;
    [self setNeedsDisplay:YES];
}

- (NSDictionary *)zoneForID:(NSString *)zid {
    for (NSDictionary *z in _zones) {
        if ([z[@"id"] isEqualToString:zid]) return z;
    }
    return nil;
}

- (void)drawRadialGlowAt:(CGPoint)center radius:(CGFloat)radius color:(NSColor *)color ctx:(CGContextRef)ctx {
    CGColorSpaceRef space = CGColorSpaceCreateDeviceRGB();
    NSColor *cInner = [color colorUsingColorSpace:[NSColorSpace sRGBColorSpace]];
    if (!cInner) { CGColorSpaceRelease(space); return; }
    CGFloat r = cInner.redComponent, g = cInner.greenComponent, b = cInner.blueComponent, a = cInner.alphaComponent;
    CGFloat comps[8] = { r, g, b, a, r, g, b, 0.0 };
    CGFloat locs[2] = { 0.0, 1.0 };
    CGGradientRef grad = CGGradientCreateWithColorComponents(space, comps, locs, 2);
    if (grad) {
        CGContextDrawRadialGradient(ctx, grad, center, 1.0, center, radius, kCGGradientDrawsAfterEndLocation);
        CGGradientRelease(grad);
    }
    CGColorSpaceRelease(space);
}

- (void)drawRect:(NSRect)dirtyRect {
    [super drawRect:dirtyRect];
    CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
    if (!ctx) return;

    CGFloat W = self.bounds.size.width;
    CGFloat H = self.bounds.size.height;

    // 1. Subtle HUD horizontal gridlines behind the silhouette.
    CGContextSaveGState(ctx);
    CGContextSetStrokeColorWithColor(ctx, [NSColor colorWithWhite:1.0 alpha:0.04].CGColor);
    CGContextSetLineWidth(ctx, 0.5);
    for (CGFloat gy = 14; gy < H - 8; gy += 16) {
        CGContextMoveToPoint(ctx, 8, gy);
        CGContextAddLineToPoint(ctx, W - 8, gy);
    }
    CGContextStrokePath(ctx);
    CGContextRestoreGState(ctx);

    // Center the 194pt silhouette & callouts vertically within the box (when
    // 2 health profiles are shown, the box stretches to align with the right column).
    CGFloat centerOffsetY = floor((H - 194.0) / 2.0) - 18.0;
    CGContextSaveGState(ctx);
    CGContextTranslateCTM(ctx, 0.0, centerOffsetY);

    // 2. Lookup live zone severity levels.
    NSDictionary *zBrain = [self zoneForID:@"brain"];
    NSDictionary *zUpper = [self zoneForID:@"upper"];
    NSDictionary *zLungs = [self zoneForID:@"lungs"];
    NSDictionary *zHeart = [self zoneForID:@"heart"];

    NSInteger lvlBrain = zBrain ? [zBrain[@"level"] integerValue] : 0;
    NSInteger lvlUpper = zUpper ? [zUpper[@"level"] integerValue] : 0;
    NSInteger lvlLungs = zLungs ? [zLungs[@"level"] integerValue] : 0;
    NSInteger lvlHeart = zHeart ? [zHeart[@"level"] integerValue] : 0;

    // Center X of the anatomical silhouette on the left side of the diagram.
    CGFloat cx = 56.0;

    // 3. Draw human anatomical silhouette (head, neck, shoulders, arms, torso, hips).
    CGContextSaveGState(ctx);
    CGMutablePathRef body = CGPathCreateMutable();
    // Head oval
    CGPathAddEllipseInRect(body, NULL, CGRectMake(cx - 14.5, 165.0, 29.0, 34.0));
    CGContextAddPath(ctx, body);
    CGContextSetFillColorWithColor(ctx, [NSColor colorWithRed:0.55 green:0.78 blue:1.0 alpha:0.10].CGColor);
    CGContextSetStrokeColorWithColor(ctx, [NSColor colorWithRed:0.78 green:0.89 blue:1.0 alpha:0.55].CGColor);
    CGContextSetLineWidth(ctx, 1.35);
    CGContextDrawPath(ctx, kCGPathFillStroke);
    CGPathRelease(body);

    // Torso, neck, shoulders, arms, and upper legs
    CGMutablePathRef torso = CGPathCreateMutable();
    // Start at left neck base
    CGPathMoveToPoint(torso, NULL, cx - 6.5, 166.0);
    CGPathAddLineToPoint(torso, NULL, cx - 7.5, 155.0);
    // Left shoulder & outer arm
    CGPathAddQuadCurveToPoint(torso, NULL, cx - 26.0, 152.0, cx - 32.0, 138.0);
    CGPathAddLineToPoint(torso, NULL, cx - 38.0, 92.0);
    CGPathAddQuadCurveToPoint(torso, NULL, cx - 39.0, 84.0, cx - 33.0, 84.0);
    CGPathAddLineToPoint(torso, NULL, cx - 28.0, 86.0);
    // Left inner arm up to armpit
    CGPathAddLineToPoint(torso, NULL, cx - 23.0, 128.0);
    // Left torso side down to hip & leg
    CGPathAddCurveToPoint(torso, NULL, cx - 21.0, 108.0, cx - 23.0, 86.0, cx - 21.0, 68.0);
    CGPathAddLineToPoint(torso, NULL, cx - 19.0, 32.0);
    CGPathAddLineToPoint(torso, NULL, cx - 5.0, 32.0);
    // Inner groin arch
    CGPathAddLineToPoint(torso, NULL, cx - 2.0, 68.0);
    CGPathAddQuadCurveToPoint(torso, NULL, cx, 71.0, cx + 2.0, 68.0);
    // Right leg
    CGPathAddLineToPoint(torso, NULL, cx + 5.0, 32.0);
    CGPathAddLineToPoint(torso, NULL, cx + 19.0, 32.0);
    // Right hip & torso up to armpit
    CGPathAddLineToPoint(torso, NULL, cx + 21.0, 68.0);
    CGPathAddCurveToPoint(torso, NULL, cx + 23.0, 86.0, cx + 21.0, 108.0, cx + 23.0, 128.0);
    // Right inner arm down to hand
    CGPathAddLineToPoint(torso, NULL, cx + 28.0, 86.0);
    CGPathAddLineToPoint(torso, NULL, cx + 33.0, 84.0);
    CGPathAddQuadCurveToPoint(torso, NULL, cx + 39.0, 84.0, cx + 38.0, 92.0);
    // Right outer arm & shoulder
    CGPathAddLineToPoint(torso, NULL, cx + 32.0, 138.0);
    CGPathAddQuadCurveToPoint(torso, NULL, cx + 26.0, 152.0, cx + 7.5, 155.0);
    CGPathAddLineToPoint(torso, NULL, cx + 6.5, 166.0);
    CGPathCloseSubpath(torso);

    CGContextAddPath(ctx, torso);
    CGContextSetFillColorWithColor(ctx, [NSColor colorWithRed:0.55 green:0.78 blue:1.0 alpha:0.10].CGColor);
    CGContextSetStrokeColorWithColor(ctx, [NSColor colorWithRed:0.78 green:0.89 blue:1.0 alpha:0.55].CGColor);
    CGContextSetLineWidth(ctx, 1.35);
    CGContextDrawPath(ctx, kCGPathFillStroke);
    CGPathRelease(torso);
    CGContextRestoreGState(ctx);

    // 4. Organ Zone 1: Brain & Nervous System (cranium).
    CGPoint ptBrain = CGPointMake(cx, 185.0);
    NSColor *cBrain = wwSeverityColor(lvlBrain, 1.0);
    [self drawRadialGlowAt:ptBrain radius:(lvlBrain >= 3 ? 17.0 : 12.0)
                     color:wwSeverityColor(lvlBrain, lvlBrain >= 3 ? 0.55 : 0.30) ctx:ctx];
    CGContextSaveGState(ctx);
    CGMutablePathRef brainL = CGPathCreateMutable();
    CGPathAddEllipseInRect(brainL, NULL, CGRectMake(cx - 10.0, 179.0, 10.5, 14.0));
    CGPathAddEllipseInRect(brainL, NULL, CGRectMake(cx - 0.5, 179.0, 10.5, 14.0));
    CGContextAddPath(ctx, brainL);
    CGContextSetFillColorWithColor(ctx, [cBrain colorWithAlphaComponent:0.45].CGColor);
    CGContextSetStrokeColorWithColor(ctx, [cBrain colorWithAlphaComponent:0.95].CGColor);
    CGContextSetLineWidth(ctx, 1.0);
    CGContextDrawPath(ctx, kCGPathFillStroke);
    CGPathRelease(brainL);
    CGContextRestoreGState(ctx);

    // 5. Organ Zone 2: Eyes, Nose & Upper Airways (sinus/throat + trachea).
    CGPoint ptUpper = CGPointMake(cx, 162.0);
    NSColor *cUpper = wwSeverityColor(lvlUpper, 1.0);
    [self drawRadialGlowAt:CGPointMake(cx, 168.0) radius:(lvlUpper >= 3 ? 15.0 : 10.0)
                     color:wwSeverityColor(lvlUpper, lvlUpper >= 3 ? 0.50 : 0.25) ctx:ctx];
    CGContextSaveGState(ctx);
    // Eye/sinus bridge dots
    CGContextSetFillColorWithColor(ctx, [cUpper colorWithAlphaComponent:0.85].CGColor);
    CGContextFillEllipseInRect(ctx, CGRectMake(cx - 6.5, 175.0, 4.0, 2.5));
    CGContextFillEllipseInRect(ctx, CGRectMake(cx + 2.5, 175.0, 4.0, 2.5));
    // Trachea stem + primary bronchi fork
    CGContextSetStrokeColorWithColor(ctx, [cUpper colorWithAlphaComponent:0.95].CGColor);
    CGContextSetLineWidth(ctx, 2.2);
    CGContextSetLineCap(ctx, kCGLineCapRound);
    CGContextMoveToPoint(ctx, cx, 171.0);
    CGContextAddLineToPoint(ctx, cx, 142.0);
    CGContextMoveToPoint(ctx, cx, 143.0);
    CGContextAddLineToPoint(ctx, cx - 8.0, 136.0);
    CGContextMoveToPoint(ctx, cx, 143.0);
    CGContextAddLineToPoint(ctx, cx + 8.0, 136.0);
    CGContextStrokePath(ctx);
    CGContextRestoreGState(ctx);

    // 6. Organ Zone 3: Lungs & Bronchi (paired lobes).
    CGPoint ptLungs = CGPointMake(cx + 12.0, 128.0);
    NSColor *cLungs = wwSeverityColor(lvlLungs, 1.0);
    [self drawRadialGlowAt:CGPointMake(cx, 126.0) radius:(lvlLungs >= 3 ? 28.0 : 20.0)
                     color:wwSeverityColor(lvlLungs, lvlLungs >= 3 ? 0.48 : 0.24) ctx:ctx];
    CGContextSaveGState(ctx);
    // Left lung (viewer's left)
    CGMutablePathRef leftLung = CGPathCreateMutable();
    CGPathMoveToPoint(leftLung, NULL, cx - 3.0, 144.0);
    CGPathAddCurveToPoint(leftLung, NULL, cx - 15.0, 143.0, cx - 20.0, 126.0, cx - 18.0, 110.0);
    CGPathAddQuadCurveToPoint(leftLung, NULL, cx - 10.0, 107.0, cx - 3.0, 111.0);
    CGPathCloseSubpath(leftLung);

    // Right lung (viewer's right, slightly notched for heart)
    CGMutablePathRef rightLung = CGPathCreateMutable();
    CGPathMoveToPoint(rightLung, NULL, cx + 3.0, 144.0);
    CGPathAddCurveToPoint(rightLung, NULL, cx + 15.0, 143.0, cx + 20.0, 126.0, cx + 18.0, 110.0);
    CGPathAddQuadCurveToPoint(rightLung, NULL, cx + 11.0, 107.0, cx + 6.0, 111.0);
    CGPathAddQuadCurveToPoint(rightLung, NULL, cx + 9.0, 118.0, cx + 3.0, 125.0);
    CGPathCloseSubpath(rightLung);

    CGContextSetFillColorWithColor(ctx, [cLungs colorWithAlphaComponent:0.42].CGColor);
    CGContextSetStrokeColorWithColor(ctx, [cLungs colorWithAlphaComponent:0.95].CGColor);
    CGContextSetLineWidth(ctx, 1.15);
    CGContextAddPath(ctx, leftLung);
    CGContextAddPath(ctx, rightLung);
    CGContextDrawPath(ctx, kCGPathFillStroke);
    CGPathRelease(leftLung);
    CGPathRelease(rightLung);
    CGContextRestoreGState(ctx);

    // 7. Organ Zone 4: Heart & Bloodstream (anatomical left = viewer's right).
    CGPoint ptHeart = CGPointMake(cx + 4.5, 114.0);
    NSColor *cHeart = wwSeverityColor(lvlHeart, 1.0);
    [self drawRadialGlowAt:ptHeart radius:(lvlHeart >= 3 ? 16.0 : 11.0)
                     color:wwSeverityColor(lvlHeart, lvlHeart >= 3 ? 0.58 : 0.30) ctx:ctx];
    CGContextSaveGState(ctx);
    CGMutablePathRef heart = CGPathCreateMutable();
    CGFloat hx = ptHeart.x, hy = ptHeart.y;
    CGPathMoveToPoint(heart, NULL, hx, hy - 6.5);
    CGPathAddCurveToPoint(heart, NULL, hx - 7.5, hy - 1.5, hx - 7.5, hy + 5.5, hx - 2.5, hy + 6.0);
    CGPathAddQuadCurveToPoint(heart, NULL, hx, hy + 6.0, hx, hy + 3.0);
    CGPathAddQuadCurveToPoint(heart, NULL, hx, hy + 6.0, hx + 2.5, hy + 6.0);
    CGPathAddCurveToPoint(heart, NULL, hx + 7.5, hy + 5.5, hx + 7.5, hy - 1.5, hx, hy - 6.5);
    CGPathCloseSubpath(heart);

    CGContextAddPath(ctx, heart);
    CGContextSetFillColorWithColor(ctx, [cHeart colorWithAlphaComponent:0.78].CGColor);
    CGContextSetStrokeColorWithColor(ctx, [NSColor colorWithWhite:1.0 alpha:0.85].CGColor);
    CGContextSetLineWidth(ctx, 0.85);
    CGContextDrawPath(ctx, kCGPathFillStroke);
    CGPathRelease(heart);

    // Subtle cardiovascular pulse ring when heart stress is raised.
    if (lvlHeart >= 3) {
        CGContextSetStrokeColorWithColor(ctx, [cHeart colorWithAlphaComponent:0.65].CGColor);
        CGContextSetLineWidth(ctx, 1.0);
        CGContextStrokeEllipseInRect(ctx, CGRectMake(hx - 10.0, hy - 10.0, 20.0, 20.0));
    }
    CGContextRestoreGState(ctx);

    // 8. Right-side callouts with crisp leader lines for all 4 zones.
    struct {
        NSString *zid;
        NSString *fallbackName;
        CGPoint anchor;
        CGFloat rowY;
    } callouts[4] = {
        { @"brain", @"Brain & O₂",      ptBrain, 184.0 },
        { @"upper", @"Eyes & Airways",  ptUpper, 148.0 },
        { @"lungs", @"Lungs & Bronchi", ptLungs, 112.0 },
        { @"heart", @"Heart & Blood",   ptHeart,  76.0 },
    };

    CGFloat labelX = 116.0;
    NSFont *nameFont = [NSFont boldSystemFontOfSize:9.5];
    NSFont *subFont  = [NSFont systemFontOfSize:8.5];

    for (int i = 0; i < 4; i++) {
        NSDictionary *z = [self zoneForID:callouts[i].zid];
        NSInteger lvl = z ? [z[@"level"] integerValue] : 0;
        NSString *zName = z[@"name"] ?: callouts[i].fallbackName;
        NSArray<NSString *> *polls = [z[@"pollutants"] isKindOfClass:[NSArray class]] ? z[@"pollutants"] : @[];
        NSString *pollStr = polls.count > 0 ? [polls componentsJoinedByString:@" · "] : @"Clean";
        NSColor *zc = wwSeverityColor(lvl, 1.0);

        CGFloat ry = callouts[i].rowY;
        CGPoint anc = callouts[i].anchor;

        // Leader line (anchor -> elbow -> label dot)
        CGContextSaveGState(ctx);
        CGContextSetStrokeColorWithColor(ctx, [zc colorWithAlphaComponent:0.65].CGColor);
        CGContextSetLineWidth(ctx, 0.9);
        CGContextMoveToPoint(ctx, anc.x + 4.0, anc.y);
        CGContextAddLineToPoint(ctx, labelX - 10.0, ry + 5.0);
        CGContextAddLineToPoint(ctx, labelX - 4.0, ry + 5.0);
        CGContextStrokePath(ctx);

        // Severity dot next to callout
        CGContextSetFillColorWithColor(ctx, zc.CGColor);
        CGContextFillEllipseInRect(ctx, CGRectMake(labelX - 2.0, ry + 2.0, 6.0, 6.0));
        CGContextRestoreGState(ctx);

        // Zone title
        NSDictionary *nameAttrs = @{
            NSFontAttributeName: nameFont,
            NSForegroundColorAttributeName: [NSColor whiteColor],
        };
        [zName drawInRect:NSMakeRect(labelX + 7.0, ry - 1.0, W - labelX - 12.0, 13.0)
           withAttributes:nameAttrs];

        // Pollutants affecting this zone
        NSMutableParagraphStyle *subPara = [[[NSMutableParagraphStyle alloc] init] autorelease];
        subPara.lineBreakMode = NSLineBreakByTruncatingTail;
        NSDictionary *subAttrs = @{
            NSFontAttributeName: subFont,
            NSForegroundColorAttributeName: [zc colorWithAlphaComponent:0.95],
            NSParagraphStyleAttributeName: subPara,
        };
        [pollStr drawInRect:NSMakeRect(labelX + 7.0, ry - 12.5, W - labelX - 12.0, 12.0)
             withAttributes:subAttrs];
    }

    CGContextRestoreGState(ctx);
}

- (void)dealloc {
    [_zones release];
    [_summaryNote release];
    [super dealloc];
}

@end

// WWHealthPanelView is the full Health & Air Quality layout shown inside a
// WWCityCardView when WWViewModeHealth is active.
@interface WWHealthPanelView : NSView
@property (nonatomic, strong) NSTextField *cityLbl;
@property (nonatomic, strong) NSTextField *timeLbl;
@property (nonatomic, strong) NSTextField *dateLbl;
@property (nonatomic, strong) NSImageView *iconView;
@property (nonatomic, strong) NSTextField *tempLbl;
@property (nonatomic, strong) NSTextField *uvBadge;
@property (nonatomic, strong) NSTextField *aqiBadge;
@property (nonatomic, strong) WWBodyImpactView *bodyView;
@property (nonatomic, strong) NSStackView *pollutantsStack;
@property (nonatomic, strong) NSStackView *profilesStack;
@property (nonatomic, strong) NSView *summaryBar;
@property (nonatomic, strong) NSView *summaryDot;
@property (nonatomic, strong) NSTextField *summaryLbl;
@end

@implementation WWHealthPanelView

static NSTextField *wwBadgeLabel(NSString *text, CGFloat size, NSColor *bg) {
    NSTextField *f = lbl(text, size, YES);
    f.alignment = NSTextAlignmentCenter;
    f.wantsLayer = YES;
    f.layer.cornerRadius = 6.0;
    f.layer.masksToBounds = YES;
    f.layer.backgroundColor = bg.CGColor;
    [f setContentHuggingPriority:NSLayoutPriorityRequired
                  forOrientation:NSLayoutConstraintOrientationHorizontal];
    [f setContentCompressionResistancePriority:NSLayoutPriorityRequired
                                forOrientation:NSLayoutConstraintOrientationHorizontal];
    return f;
}

- (instancetype)initWithCity:(NSString *)city region:(NSString *)region {
    self = [super initWithFrame:NSZeroRect];
    if (!self) return nil;
    self.translatesAutoresizingMaskIntoConstraints = NO;

    // ── Compact Weather Header ────────────────────────────────────────────────
    _cityLbl = [lbl([NSString stringWithFormat:@"%@, %@", city, region], 14, YES) retain];
    _timeLbl = [lbl(@"--:--", 13, YES) retain];
    _timeLbl.textColor = [NSColor colorWithWhite:0.92 alpha:1.0];
    _dateLbl = [subLbl(@"", 10) retain];

    NSStackView *leftHeader = [NSStackView stackViewWithViews:@[_cityLbl, _timeLbl, _dateLbl]];
    leftHeader.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    leftHeader.alignment = NSLayoutAttributeBaseline;
    leftHeader.spacing = 8;
    leftHeader.translatesAutoresizingMaskIntoConstraints = NO;

    _iconView = [[NSImageView alloc] init];
    _iconView.translatesAutoresizingMaskIntoConstraints = NO;
    _iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
    [NSLayoutConstraint activateConstraints:@[
        [_iconView.widthAnchor  constraintEqualToConstant:26],
        [_iconView.heightAnchor constraintEqualToConstant:26],
    ]];

    _tempLbl = [lbl(@"--°C", 16, YES) retain];

    _uvBadge = [wwBadgeLabel(@" ☀ UV -- ", 9.5, [NSColor colorWithWhite:1.0 alpha:0.12]) retain];
    _aqiBadge = [wwBadgeLabel(@" AQI -- ", 10, wwSeverityColor(0, 0.30)) retain];

    NSStackView *rightHeader = [NSStackView stackViewWithViews:@[_iconView, _tempLbl, _uvBadge, _aqiBadge]];
    rightHeader.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    rightHeader.alignment = NSLayoutAttributeCenterY;
    rightHeader.spacing = 6;
    rightHeader.translatesAutoresizingMaskIntoConstraints = NO;

    NSView *hdrSpacer = [[[NSView alloc] init] autorelease];
    hdrSpacer.translatesAutoresizingMaskIntoConstraints = NO;
    [hdrSpacer setContentHuggingPriority:NSLayoutPriorityDefaultLow
                          forOrientation:NSLayoutConstraintOrientationHorizontal];

    NSStackView *header = [NSStackView stackViewWithViews:@[leftHeader, hdrSpacer, rightHeader]];
    header.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    header.alignment = NSLayoutAttributeCenterY;
    header.spacing = 6;
    header.translatesAutoresizingMaskIntoConstraints = NO;

    // Thin divider under header
    NSView *divider = [[[NSView alloc] init] autorelease];
    divider.translatesAutoresizingMaskIntoConstraints = NO;
    divider.wantsLayer = YES;
    divider.layer.backgroundColor = [NSColor colorWithWhite:1.0 alpha:0.12].CGColor;
    [divider.heightAnchor constraintEqualToConstant:1.0].active = YES;

    // ── Left: Human Body Impact Illustration ──────────────────────────────────
    _bodyView = [[WWBodyImpactView alloc] initWithFrame:NSZeroRect];
    [NSLayoutConstraint activateConstraints:@[
        [_bodyView.widthAnchor  constraintEqualToConstant:226],
        [_bodyView.heightAnchor constraintGreaterThanOrEqualToConstant:194],
    ]];

    // ── Right: Pollutants + Health Profiles ───────────────────────────────────
    NSTextField *pollHdr = subLbl(@"AIR QUALITY & POLLUTANTS", 8.5);
    pollHdr.font = [NSFont boldSystemFontOfSize:8.5];
    pollHdr.textColor = [NSColor colorWithWhite:0.72 alpha:1.0];
    [pollHdr setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationVertical];

    _pollutantsStack = [[NSStackView alloc] initWithFrame:NSZeroRect];
    _pollutantsStack.orientation = NSUserInterfaceLayoutOrientationVertical;
    _pollutantsStack.alignment = NSLayoutAttributeLeading;
    _pollutantsStack.spacing = 4;
    _pollutantsStack.translatesAutoresizingMaskIntoConstraints = NO;
    [_pollutantsStack setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationVertical];

    NSTextField *profHdr = subLbl(@"HEALTH PROFILES", 8.5);
    profHdr.font = [NSFont boldSystemFontOfSize:8.5];
    profHdr.textColor = [NSColor colorWithWhite:0.72 alpha:1.0];
    [profHdr setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationVertical];

    _profilesStack = [[NSStackView alloc] initWithFrame:NSZeroRect];
    _profilesStack.orientation = NSUserInterfaceLayoutOrientationVertical;
    _profilesStack.alignment = NSLayoutAttributeLeading;
    _profilesStack.spacing = 4;
    _profilesStack.translatesAutoresizingMaskIntoConstraints = NO;
    [_profilesStack setContentHuggingPriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationVertical];

    NSStackView *rightCol = [NSStackView stackViewWithViews:@[pollHdr, _pollutantsStack, profHdr, _profilesStack]];
    rightCol.orientation = NSUserInterfaceLayoutOrientationVertical;
    rightCol.alignment = NSLayoutAttributeLeading;
    rightCol.spacing = 5;
    rightCol.translatesAutoresizingMaskIntoConstraints = NO;
    [rightCol.widthAnchor constraintEqualToConstant:316].active = YES;

    NSStackView *bodyRow = [NSStackView stackViewWithViews:@[_bodyView, rightCol]];
    bodyRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    bodyRow.alignment = NSLayoutAttributeTop;
    bodyRow.spacing = 10;
    bodyRow.translatesAutoresizingMaskIntoConstraints = NO;
    // Keep left body panel and right column equal height so their bottom edges
    // always align flush (1 profile expands right profile card; 2 profiles stretch left panel).
    [_bodyView.heightAnchor constraintEqualToAnchor:bodyRow.heightAnchor].active = YES;
    [rightCol.heightAnchor constraintEqualToAnchor:bodyRow.heightAnchor].active = YES;

    // ── Full-width Physiological Summary Footer ───────────────────────────────
    _summaryBar = [[NSView alloc] initWithFrame:NSZeroRect];
    _summaryBar.translatesAutoresizingMaskIntoConstraints = NO;
    _summaryBar.wantsLayer = YES;
    _summaryBar.layer.cornerRadius = 6.0;
    _summaryBar.layer.borderWidth = 0.5;
    _summaryBar.layer.borderColor = wwSeverityColor(0, 0.25).CGColor;
    _summaryBar.layer.backgroundColor = wwSeverityColor(0, 0.14).CGColor;

    _summaryDot = [[NSView alloc] initWithFrame:NSZeroRect];
    _summaryDot.translatesAutoresizingMaskIntoConstraints = NO;
    _summaryDot.wantsLayer = YES;
    _summaryDot.layer.cornerRadius = 3.5;
    _summaryDot.layer.backgroundColor = wwSeverityColor(0, 1.0).CGColor;

    _summaryLbl = [lbl(@"Waiting for live air quality telemetry…", 9.5, NO) retain];
    _summaryLbl.textColor = [NSColor colorWithWhite:0.93 alpha:1.0];
    _summaryLbl.lineBreakMode = NSLineBreakByTruncatingTail;

    [_summaryBar addSubview:_summaryDot];
    [_summaryBar addSubview:_summaryLbl];
    [NSLayoutConstraint activateConstraints:@[
        [_summaryBar.widthAnchor  constraintEqualToConstant:kHealthCardW - 28],
        [_summaryBar.heightAnchor constraintEqualToConstant:24],
        [_summaryDot.widthAnchor  constraintEqualToConstant:7],
        [_summaryDot.heightAnchor constraintEqualToConstant:7],
        [_summaryDot.leadingAnchor constraintEqualToAnchor:_summaryBar.leadingAnchor constant:10],
        [_summaryDot.centerYAnchor constraintEqualToAnchor:_summaryBar.centerYAnchor],
        [_summaryLbl.leadingAnchor constraintEqualToAnchor:_summaryDot.trailingAnchor constant:7],
        [_summaryLbl.trailingAnchor constraintEqualToAnchor:_summaryBar.trailingAnchor constant:-10],
        [_summaryLbl.centerYAnchor constraintEqualToAnchor:_summaryBar.centerYAnchor],
    ]];

    NSStackView *mainStack = [NSStackView stackViewWithViews:@[header, divider, bodyRow, _summaryBar]];
    mainStack.orientation = NSUserInterfaceLayoutOrientationVertical;
    mainStack.alignment = NSLayoutAttributeLeading;
    mainStack.spacing = 7;
    mainStack.translatesAutoresizingMaskIntoConstraints = NO;
    [self addSubview:mainStack];

    [NSLayoutConstraint activateConstraints:@[
        [mainStack.leadingAnchor  constraintEqualToAnchor:self.leadingAnchor],
        [mainStack.trailingAnchor constraintEqualToAnchor:self.trailingAnchor],
        [mainStack.topAnchor      constraintEqualToAnchor:self.topAnchor],
        [mainStack.bottomAnchor   constraintEqualToAnchor:self.bottomAnchor],
        [header.widthAnchor       constraintEqualToConstant:kHealthCardW - 28],
        [divider.widthAnchor      constraintEqualToConstant:kHealthCardW - 28],
    ]];

    return self;
}

- (NSView *)makePollutantPill:(NSDictionary *)item width:(CGFloat)pillW {
    NSView *pill = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
    pill.translatesAutoresizingMaskIntoConstraints = NO;
    pill.wantsLayer = YES;
    pill.layer.cornerRadius = 6.0;
    pill.layer.borderWidth = 0.5;
    NSInteger level = [item[@"level"] integerValue];
    NSColor *sc = wwSeverityColor(level, 1.0);
    pill.layer.borderColor = [sc colorWithAlphaComponent:0.35].CGColor;
    pill.layer.backgroundColor = [NSColor colorWithWhite:1.0 alpha:0.06].CGColor;

    // Severity dot
    NSView *dot = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
    dot.translatesAutoresizingMaskIntoConstraints = NO;
    dot.wantsLayer = YES;
    dot.layer.cornerRadius = 3.5;
    dot.layer.backgroundColor = sc.CGColor;

    NSTextField *sym = lbl(item[@"symbol"] ?: @"", 10, YES);
    NSTextField *val = lbl(item[@"valueText"] ?: @"", 9.5, NO);
    val.textColor = [NSColor colorWithWhite:0.92 alpha:1.0];
    val.alignment = NSTextAlignmentRight;

    NSTextField *tgt = subLbl(item[@"targets"] ?: @"", 8.0);
    tgt.textColor = [sc colorWithAlphaComponent:0.90];

    // 5-segment mini bar
    NSView *barBg = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
    barBg.translatesAutoresizingMaskIntoConstraints = NO;
    barBg.wantsLayer = YES;
    barBg.layer.cornerRadius = 1.5;
    barBg.layer.backgroundColor = [NSColor colorWithWhite:1.0 alpha:0.12].CGColor;

    NSView *barFill = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
    barFill.translatesAutoresizingMaskIntoConstraints = NO;
    barFill.wantsLayer = YES;
    barFill.layer.cornerRadius = 1.5;
    barFill.layer.backgroundColor = sc.CGColor;
    [barBg addSubview:barFill];

    CGFloat frac = MAX(0.18, MIN(1.0, (CGFloat)level / 5.0));

    [pill addSubview:dot];
    [pill addSubview:sym];
    [pill addSubview:val];
    [pill addSubview:tgt];
    [pill addSubview:barBg];

    [NSLayoutConstraint activateConstraints:@[
        [pill.widthAnchor constraintEqualToConstant:pillW],
        [pill.heightAnchor constraintEqualToConstant:34],

        [dot.widthAnchor constraintEqualToConstant:7],
        [dot.heightAnchor constraintEqualToConstant:7],
        [dot.leadingAnchor constraintEqualToAnchor:pill.leadingAnchor constant:7],
        [dot.topAnchor constraintEqualToAnchor:pill.topAnchor constant:7],

        [sym.leadingAnchor constraintEqualToAnchor:dot.trailingAnchor constant:5],
        [sym.centerYAnchor constraintEqualToAnchor:dot.centerYAnchor],

        [val.trailingAnchor constraintEqualToAnchor:pill.trailingAnchor constant:-7],
        [val.centerYAnchor constraintEqualToAnchor:dot.centerYAnchor],

        [tgt.leadingAnchor constraintEqualToAnchor:pill.leadingAnchor constant:7],
        [tgt.bottomAnchor constraintEqualToAnchor:pill.bottomAnchor constant:-4],

        [barBg.trailingAnchor constraintEqualToAnchor:pill.trailingAnchor constant:-7],
        [barBg.centerYAnchor constraintEqualToAnchor:tgt.centerYAnchor],
        [barBg.widthAnchor constraintEqualToConstant:44],
        [barBg.heightAnchor constraintEqualToConstant:3.5],

        [barFill.leadingAnchor constraintEqualToAnchor:barBg.leadingAnchor],
        [barFill.topAnchor constraintEqualToAnchor:barBg.topAnchor],
        [barFill.bottomAnchor constraintEqualToAnchor:barBg.bottomAnchor],
        [barFill.widthAnchor constraintEqualToAnchor:barBg.widthAnchor multiplier:frac],
    ]];
    return pill;
}

- (NSView *)makeProfileRow:(NSDictionary *)item width:(CGFloat)rowW expand:(BOOL)expand {
    NSView *row = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
    row.translatesAutoresizingMaskIntoConstraints = NO;
    row.wantsLayer = YES;
    row.layer.cornerRadius = 6.0;
    BOOL isAlert = [item[@"isAlert"] boolValue];
    NSInteger level = [item[@"level"] integerValue];
    NSColor *badgeColor = isAlert ? wwSeverityColor(MAX(level, 3), 1.0) : wwSeverityColor(MAX(level, 1), 1.0);
    row.layer.borderWidth = 0.5;
    row.layer.borderColor = [badgeColor colorWithAlphaComponent:isAlert ? 0.45 : 0.22].CGColor;
    row.layer.backgroundColor = [badgeColor colorWithAlphaComponent:isAlert ? 0.14 : 0.06].CGColor;

    NSString *title = [NSString stringWithFormat:@"%@ %@", item[@"icon"] ?: @"🌿", item[@"label"] ?: @""];
    NSTextField *titleLbl = lbl(title, 9.5, YES);

    NSString *tagText = [NSString stringWithFormat:@" %@ ", item[@"statusTag"] ?: @"Safe"];
    NSTextField *tagLbl = wwBadgeLabel(tagText, 8.5, [badgeColor colorWithAlphaComponent:0.32]);
    tagLbl.textColor = [NSColor whiteColor];

    NSTextField *guideLbl = subLbl(item[@"guidance"] ?: @"", 8.5);
    guideLbl.textColor = [NSColor colorWithWhite:0.86 alpha:1.0];
    if (expand) {
        guideLbl.usesSingleLineMode = NO;
        guideLbl.cell.wraps = YES;
        guideLbl.lineBreakMode = NSLineBreakByWordWrapping;
        guideLbl.maximumNumberOfLines = 2;
        guideLbl.preferredMaxLayoutWidth = rowW - 14.0;
    } else {
        guideLbl.lineBreakMode = NSLineBreakByTruncatingTail;
    }

    if (expand) {
        // Single-profile mode: grow row height to fill remaining space so its
        // bottom aligns flush with the left body panel, keeping content vertically centered.
        [row setContentHuggingPriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationVertical];
        NSView *inner = [[[NSView alloc] initWithFrame:NSZeroRect] autorelease];
        inner.translatesAutoresizingMaskIntoConstraints = NO;
        [inner addSubview:titleLbl];
        [inner addSubview:tagLbl];
        [inner addSubview:guideLbl];
        [row addSubview:inner];

        [NSLayoutConstraint activateConstraints:@[
            [row.widthAnchor constraintEqualToConstant:rowW],
            [row.heightAnchor constraintGreaterThanOrEqualToConstant:34],

            [inner.leadingAnchor constraintEqualToAnchor:row.leadingAnchor constant:7],
            [inner.trailingAnchor constraintEqualToAnchor:row.trailingAnchor constant:-7],
            [inner.centerYAnchor constraintEqualToAnchor:row.centerYAnchor],
            [inner.topAnchor constraintGreaterThanOrEqualToAnchor:row.topAnchor constant:4],
            [inner.bottomAnchor constraintLessThanOrEqualToAnchor:row.bottomAnchor constant:-4],

            [titleLbl.leadingAnchor constraintEqualToAnchor:inner.leadingAnchor],
            [titleLbl.topAnchor constraintEqualToAnchor:inner.topAnchor],

            [tagLbl.trailingAnchor constraintEqualToAnchor:inner.trailingAnchor],
            [tagLbl.centerYAnchor constraintEqualToAnchor:titleLbl.centerYAnchor],

            [guideLbl.leadingAnchor constraintEqualToAnchor:inner.leadingAnchor],
            [guideLbl.trailingAnchor constraintEqualToAnchor:inner.trailingAnchor],
            [guideLbl.topAnchor constraintEqualToAnchor:titleLbl.bottomAnchor constant:3],
            [guideLbl.bottomAnchor constraintEqualToAnchor:inner.bottomAnchor],
        ]];
    } else {
        [row addSubview:titleLbl];
        [row addSubview:tagLbl];
        [row addSubview:guideLbl];

        [NSLayoutConstraint activateConstraints:@[
            [row.widthAnchor constraintEqualToConstant:rowW],
            [row.heightAnchor constraintEqualToConstant:34],

            [titleLbl.leadingAnchor constraintEqualToAnchor:row.leadingAnchor constant:7],
            [titleLbl.topAnchor constraintEqualToAnchor:row.topAnchor constant:4],

            [tagLbl.trailingAnchor constraintEqualToAnchor:row.trailingAnchor constant:-7],
            [tagLbl.centerYAnchor constraintEqualToAnchor:titleLbl.centerYAnchor],

            [guideLbl.leadingAnchor constraintEqualToAnchor:row.leadingAnchor constant:7],
            [guideLbl.trailingAnchor constraintEqualToAnchor:row.trailingAnchor constant:-7],
            [guideLbl.bottomAnchor constraintEqualToAnchor:row.bottomAnchor constant:-4],
        ]];
    }
    return row;
}

- (void)updateWithHealthJSON:(NSString *)json {
    if (json.length == 0) return;
    NSData *data = [json dataUsingEncoding:NSUTF8StringEncoding];
    if (!data) return;
    id parsed = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    if (![parsed isKindOfClass:[NSDictionary class]]) return;
    NSDictionary *dict = (NSDictionary *)parsed;

    NSInteger overall = [dict[@"overallLevel"] integerValue];
    NSString *overallLbl = dict[@"overallLabel"] ?: @"--";
    if (overall >= 1) {
        _aqiBadge.stringValue = [NSString stringWithFormat:@" AQI %ld · %@ ", (long)overall, overallLbl];
        _aqiBadge.layer.backgroundColor = wwSeverityColor(overall, 0.35).CGColor;
    } else {
        _aqiBadge.stringValue = @" AQI -- ";
        _aqiBadge.layer.backgroundColor = wwSeverityColor(0, 0.25).CGColor;
    }

    double uv = [dict[@"uvIndex"] doubleValue];
    NSInteger uvLvl = [dict[@"uvLevel"] integerValue];
    _uvBadge.stringValue = [NSString stringWithFormat:@" ☀ UV %.1f ", uv];
    _uvBadge.layer.backgroundColor = wwSeverityColor(uvLvl, 0.28).CGColor;

    NSArray *zones = [dict[@"zones"] isKindOfClass:[NSArray class]] ? dict[@"zones"] : @[];
    NSString *summary = [dict[@"summaryNote"] isKindOfClass:[NSString class]] ? dict[@"summaryNote"] : @"";
    [_bodyView updateWithZones:zones summaryNote:summary overallLevel:overall];

    // Update full-width physiological summary footer bar.
    _summaryLbl.stringValue = summary.length > 0 ? summary : @"Waiting for live air quality telemetry…";
    _summaryDot.layer.backgroundColor = wwSeverityColor(overall, 1.0).CGColor;
    _summaryBar.layer.backgroundColor = wwSeverityColor(overall, overall >= 3 ? 0.22 : 0.14).CGColor;
    _summaryBar.layer.borderColor = wwSeverityColor(overall, overall >= 3 ? 0.45 : 0.25).CGColor;

    // Rebuild pollutants 2-column grid (up to 6 pollutants to keep card sleek).
    for (NSView *v in [_pollutantsStack.arrangedSubviews copy]) {
        [_pollutantsStack removeArrangedSubview:v];
        [v removeFromSuperview];
    }
    NSArray *polls = [dict[@"pollutants"] isKindOfClass:[NSArray class]] ? dict[@"pollutants"] : @[];
    NSInteger maxPolls = MIN((NSInteger)polls.count, 6);
    CGFloat pillW = 155.0;
    if (maxPolls == 0) {
        NSTextField *empty = subLbl(@"No active pollutant readings yet", 9.0);
        [_pollutantsStack addArrangedSubview:empty];
    } else {
        for (NSInteger i = 0; i < maxPolls; i += 2) {
            NSMutableArray *rowViews = [NSMutableArray array];
            [rowViews addObject:[self makePollutantPill:polls[i] width:pillW]];
            if (i + 1 < maxPolls) {
                [rowViews addObject:[self makePollutantPill:polls[i + 1] width:pillW]];
            }
            NSStackView *rowStack = [NSStackView stackViewWithViews:rowViews];
            rowStack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
            rowStack.spacing = 6;
            rowStack.translatesAutoresizingMaskIntoConstraints = NO;
            [_pollutantsStack addArrangedSubview:rowStack];
        }
    }

    // Rebuild health profiles list (up to 2 profiles for visual balance).
    for (NSView *v in [_profilesStack.arrangedSubviews copy]) {
        [_profilesStack removeArrangedSubview:v];
        [v removeFromSuperview];
    }
    NSArray *profs = [dict[@"profiles"] isKindOfClass:[NSArray class]] ? dict[@"profiles"] : @[];
    NSInteger maxProfs = MIN((NSInteger)profs.count, 2);
    BOOL expandSingle = (maxProfs == 1);
    for (NSInteger i = 0; i < maxProfs; i++) {
        [_profilesStack addArrangedSubview:[self makeProfileRow:profs[i] width:316.0 expand:expandSingle]];
    }
}

- (void)dealloc {
    [_cityLbl release];
    [_timeLbl release];
    [_dateLbl release];
    [_iconView release];
    [_tempLbl release];
    [_uvBadge release];
    [_aqiBadge release];
    [_bodyView release];
    [_pollutantsStack release];
    [_profilesStack release];
    [_summaryBar release];
    [_summaryDot release];
    [_summaryLbl release];
    [super dealloc];
}

@end

// ── WWCityCardView ────────────────────────────────────────────────────────────

@interface WWCityCardView : NSView

// Background layers (below content)
@property (nonatomic, strong) CALayer     *bgImageLayer;
@property (nonatomic, strong) CALayer     *bgOverlayLayer;

// Content stack (fills the card, above background layers)
@property (nonatomic, strong) NSStackView *rootStack;

// Top labels
@property (nonatomic, strong) NSTextField  *cityLbl;
@property (nonatomic, strong) WWTickerView *tickerView;
@property (nonatomic, strong) NSStackView  *headerRow;
@property (nonatomic, strong) NSImageView  *iconView;
@property (nonatomic, strong) NSTextField *timeLbl;
@property (nonatomic, strong) NSTextField *dateLbl;
@property (nonatomic, strong) NSTextField *tempLbl;
@property (nonatomic, strong) WWFeelsPillView *feelsPill;
@property (nonatomic, strong) NSTextField *descLbl;

// Metrics grid (3×2)
@property (nonatomic, strong) NSGridView  *metricsGrid;
@property (nonatomic, strong) NSArray<WWMetricTile *> *metricTiles;
// order: 0=Humidity 1=Wind 2=WindGust 3=DewPoint 4=Pressure 5=UVIndex

// Air quality row
@property (nonatomic, strong) WWAirTile  *aqiTile;
@property (nonatomic, strong) NSArray<WWAirTile *> *pollTiles; // kPollSlots
@property (nonatomic, copy)   NSString   *aqiName; // localized "AQI"/"Air Quality Index" label
@property (nonatomic, strong) NSLayoutConstraint *aqiBottomConstraint;
@property (nonatomic, strong) NSArray<NSLayoutConstraint *> *pollBottomConstraints;

// Error
@property (nonatomic, strong) NSTextField *errorLbl;

// Layout containers — rebuilt when the view mode changes.
@property (nonatomic, strong) NSStackView *leftBlock;  // icon + info column (enhanced)
@property (nonatomic, strong) NSStackView *infoCol;    // time/date/temp/desc column
@property (nonatomic, strong) NSStackView *middle;     // enhanced: leftBlock | metricsGrid
@property (nonatomic, strong) NSStackView *airRow;     // AQI + pollutants
@property (nonatomic, strong) NSArray<NSLayoutConstraint *> *rootConstraints;
@property (nonatomic) WWViewMode viewMode;
@property (nonatomic) BOOL simpleMode;
@property (nonatomic) BOOL layoutApplied;
@property (nonatomic, strong) WWHealthPanelView *healthPanel;

// Simple-mode plain-text lines (compact single-line labels, no boxes).
// Metric order matches _metricTiles: 0=Humidity 1=Wind 2=WindGust 3=DewPoint
// 4=Pressure 5=UVIndex. Pollutant order matches _pollTiles.
@property (nonatomic, strong) NSArray<NSTextField *> *simpleMetricLines;
@property (nonatomic, strong) NSTextField *simpleAQILine;
@property (nonatomic, strong) NSArray<NSTextField *> *simplePollLines;
@property (nonatomic, strong) NSStackView *simpleContent; // holds the simple column
@property (nonatomic, strong) NSImageView *feelsLikeThermIcon;
@property (nonatomic, strong) WWVerticalLabel *feelsLikeLabel;
@property (nonatomic, strong) NSTextField *feelsLikeText;
@property (nonatomic, strong) NSStackView *simpleIconRow;
@property (nonatomic, strong) NSStackView *feelsLikeBox;

// State
@property (nonatomic) BOOL isNight;
@property (nonatomic) BOOL noBackground;

- (void)applyLayoutMode:(WWViewMode)mode;
- (void)setHealthJSON:(NSString *)json;

@end

// Number of simple-mode metric lines: the six _metricTiles slots plus five
// simple-only extras (6=Sunrise 7=Sunset 8=Clouds 9=Visibility 10=Precip rate).
enum { kSimpleLineCount = 11 };

// Emoji prefixes for the simple-mode metric lines (order matches _metricTiles,
// then the simple-only extras).
static NSString * const kSimpleMetricEmojis[kSimpleLineCount] = {
    @"💧", @"💨", @"🌬", @"💧", @"🌡", @"☀", @"🌅", @"🌇", @"☁", @"👁", @"🌧"
};

// wwSetStr replaces an MRC-owned NSString ivar with a copy of s.
static void wwSetStr(NSString **slot, NSString *s) {
    if (*slot == s) return;
    [*slot release];
    *slot = [s copy];
}

@implementation WWCityCardView {
    // Localized metric NAME words and the last metric VALUES for the
    // simple-mode lines, so each line renders "emoji name value" exactly like
    // the GTK / Fyne simple views regardless of which arrives first.
    // Owned under MRC (copied in wwSetStr, released in -dealloc).
    NSString *_simpleNames[kSimpleLineCount];
    NSString *_simpleValues[kSimpleLineCount];
    NSString *_simpleEmojis[kSimpleLineCount];
    NSString *_lastFeelsLabel;
    NSString *_lastFeelsValue;
}

- (instancetype)initWithCity:(NSString *)city region:(NSString *)region {
    self = [super initWithFrame:NSMakeRect(0, 0, 600, 220)];
    if (!self) return nil;
    // YES (frame-based): the container positions each card via card.frame in
    // relayoutCards. The card's internal _rootStack still uses Auto Layout,
    // pinned to the card's edges, so children lay out correctly. If this were
    // NO, Auto Layout would ignore the container's frame calls and the cards
    // would collapse on top of each other.
    self.translatesAutoresizingMaskIntoConstraints = YES;
    self.wantsLayer = YES;
    self.layer.cornerRadius  = kCardRadius;
    self.layer.masksToBounds = YES;

    // ── Background image layer ────────────────────────────────────────────────
    _bgImageLayer = [CALayer layer];
    _bgImageLayer.contentsGravity = kCAGravityResizeAspectFill;
    _bgImageLayer.frame = self.bounds;
    _bgImageLayer.autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable;
    [self.layer addSublayer:_bgImageLayer];

    // ── Dark overlay layer ────────────────────────────────────────────────────
    _bgOverlayLayer = [CALayer layer];
    _bgOverlayLayer.backgroundColor = [NSColor colorWithRed:0 green:0 blue:0 alpha:0.50].CGColor;
    _bgOverlayLayer.frame = self.bounds;
    _bgOverlayLayer.autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable;
    [self.layer addSublayer:_bgOverlayLayer];

    // ── City label + Enhanced pollution ticker header ─────────────────────────
    // Plain "City, Region" to match the GTK/Fyne simple + enhanced views. The
    // weather update overwrites this with the same format once data arrives.
    _cityLbl = lbl([NSString stringWithFormat:@"%@, %@", city, region], 14, YES);
    [_cityLbl setContentHuggingPriority:NSLayoutPriorityRequired
                         forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_cityLbl setContentCompressionResistancePriority:NSLayoutPriorityRequired
                                       forOrientation:NSLayoutConstraintOrientationHorizontal];

    _tickerView = [[WWTickerView alloc] initWithFrame:NSZeroRect];
    _tickerView.hidden = YES;

    _headerRow = [[NSStackView alloc] initWithFrame:NSZeroRect];
    _headerRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _headerRow.alignment   = NSLayoutAttributeCenterY;
    _headerRow.spacing     = 16;
    _headerRow.translatesAutoresizingMaskIntoConstraints = NO;
    [_headerRow.widthAnchor constraintEqualToConstant:kEnhancedCardW - 28].active = YES;

    // ── Weather icon ──────────────────────────────────────────────────────────
    _iconView = [[NSImageView alloc] init];
    _iconView.translatesAutoresizingMaskIntoConstraints = NO;
    _iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
    [_iconView setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_iconView setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationVertical];
    [NSLayoutConstraint activateConstraints:@[
        [_iconView.widthAnchor  constraintEqualToConstant:90],
        [_iconView.heightAnchor constraintEqualToConstant:90],
    ]];

    // ── Info labels ───────────────────────────────────────────────────────────
    _timeLbl = lbl(@"--:--:--", 20, YES);
    _timeLbl.alignment = NSTextAlignmentCenter;
    _dateLbl = subLbl(@"", 11);
    _dateLbl.alignment = NSTextAlignmentCenter;
    _tempLbl = lbl(@"--°C", 34, YES);
    _tempLbl.alignment = NSTextAlignmentCenter;

    _lastFeelsLabel = [@"Feels Like" copy];
    _lastFeelsValue = [@"--" copy];
    _feelsPill = [[WWFeelsPillView alloc] init];
    _feelsPill.label.stringValue = [NSString stringWithFormat:@"%@ %@", _lastFeelsLabel, _lastFeelsValue];

    _descLbl = subLbl(@"", 12);
    _descLbl.alignment = NSTextAlignmentCenter;
    NSFont *descBase = [NSFont systemFontOfSize:11];
    NSFont *descItalic = [[NSFontManager sharedFontManager] convertFont:descBase toHaveTrait:NSItalicFontMask];
    _descLbl.font = descItalic ? descItalic : descBase;

    _infoCol = [NSStackView stackViewWithViews:@[_timeLbl, _dateLbl, _tempLbl, _feelsPill, _descLbl]];
    _infoCol.orientation = NSUserInterfaceLayoutOrientationVertical;
    _infoCol.alignment   = NSLayoutAttributeCenterX;
    _infoCol.spacing = 2;
    _infoCol.translatesAutoresizingMaskIntoConstraints = NO;
    [_infoCol.widthAnchor constraintEqualToConstant:120].active = YES;

    // Left block: icon beside info column (centered vertically beside info column)
    _leftBlock = [NSStackView stackViewWithViews:@[_iconView, _infoCol]];
    _leftBlock.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _leftBlock.alignment   = NSLayoutAttributeCenterY;
    _leftBlock.spacing = 2;
    _leftBlock.translatesAutoresizingMaskIntoConstraints = NO;
    [_leftBlock setContentHuggingPriority:NSLayoutPriorityDefaultHigh forOrientation:NSLayoutConstraintOrientationHorizontal];

    // ── Metrics grid (NSGridView, 3×2) ────────────────────────────────────────
    NSArray<NSString *> *emojis = @[@"💧",@"💨",@"🌬",@"💧",@"🌡",@"☀"];
    NSArray<NSString *> *names  = @[@"Humidity",@"Wind",@"Wind Gust",@"Dew Point",@"Pressure",@"UV Index"];
    NSMutableArray *tiles = [NSMutableArray array];
    for (int i = 0; i < 6; i++) {
        [tiles addObject:[[WWMetricTile alloc] initWithEmoji:emojis[i] name:names[i]]];
    }
    _metricTiles = [tiles copy];

    NSArray *row0 = @[_metricTiles[0], _metricTiles[1], _metricTiles[2]];
    NSArray *row1 = @[_metricTiles[3], _metricTiles[4], _metricTiles[5]];
    _metricsGrid = [NSGridView gridViewWithViews:@[row0, row1]];
    _metricsGrid.translatesAutoresizingMaskIntoConstraints = NO;
    _metricsGrid.rowSpacing    = 3;
    _metricsGrid.columnSpacing = 2;
    [_metricsGrid setContentHuggingPriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_metricsGrid setContentHuggingPriority:NSLayoutPriorityDefaultHigh forOrientation:NSLayoutConstraintOrientationVertical];
    for (NSInteger col = 0; col < _metricsGrid.numberOfColumns; col++) {
        [_metricsGrid columnAtIndex:col].xPlacement = NSGridCellPlacementFill;
    }
    [self updateMetricTileWidths];

    // Middle row: left info block + metrics grid (enhanced arrangement).
    _middle = [NSStackView stackViewWithViews:@[_leftBlock, _metricsGrid]];
    _middle.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _middle.alignment   = NSLayoutAttributeCenterY;
    _middle.spacing = 4;
    _middle.translatesAutoresizingMaskIntoConstraints = NO;

    // ── Air quality row ───────────────────────────────────────────────────────
    NSArray<NSString *> *pollNames = @[@"CO",@"NO",@"NO₂",@"O₃",@"SO₂",@"NH₃",@"PM2.5",@"PM10"];
    NSMutableArray *ptiles = [NSMutableArray array];
    for (int i = 0; i < kPollSlots; i++) {
        WWAirTile *pt = [[WWAirTile alloc] initWithName:pollNames[i]];
        pt.hidden = YES;
        [ptiles addObject:pt];
    }
    _pollTiles = [ptiles copy];

    _aqiTile = [[WWAirTile alloc] initWithName:@"AQI"];
    _aqiTile.hidden = YES;

    // Air row: AQI on left, spacer, pollutants on right
    NSView *airSpacer = [[NSView alloc] init];
    airSpacer.translatesAutoresizingMaskIntoConstraints = NO;
    [airSpacer setContentHuggingPriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];

    NSMutableArray *airViews = [NSMutableArray arrayWithObject:_aqiTile];
    [airViews addObject:airSpacer];
    [airViews addObjectsFromArray:_pollTiles];

    _airRow = [NSStackView stackViewWithViews:airViews];
    _airRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _airRow.alignment   = NSLayoutAttributeTop;
    _airRow.spacing = 6;
    _airRow.translatesAutoresizingMaskIntoConstraints = NO;
    _airRow.hidden = YES;

    NSMutableArray *bConstraints = [NSMutableArray array];
    for (WWAirTile *pt in _pollTiles) {
        NSLayoutConstraint *c = [pt.bottomAnchor constraintEqualToAnchor:_airRow.bottomAnchor];
        c.active = NO;
        [bConstraints addObject:c];
    }
    _pollBottomConstraints = [bConstraints copy];
    _aqiBottomConstraint = [[_aqiTile.bottomAnchor constraintEqualToAnchor:_airRow.bottomAnchor] retain];
    _aqiBottomConstraint.active = NO;

    // ── Simple-mode plain-text lines ──────────────────────────────────────────
    // These mirror the classic compact widget (image "simple"): one text line
    // per metric/pollutant, small emoji prefix, no boxes.
    // NOTE: this file is compiled under MANUAL reference counting (no ARC).
    // Views added into the hierarchy are retained by their superview, but these
    // simple-mode labels are NOT in the hierarchy while the card is in enhanced
    // mode, so we must retain them explicitly or they get freed after init and
    // crash when data updates touch them. The arrays are held by -copy (which
    // returns an owned +1 object); the standalone AQI label is retained here.
    NSMutableArray *sMetrics = [NSMutableArray array];
    NSArray<NSString *> *extraNames = @[@"Sunrise",@"Sunset",@"Clouds",@"Visibility",@"Precip Rate"];
    for (int i = 0; i < kSimpleLineCount; i++) {
        NSTextField *m = subLbl(@"", 10);
        m.alignment = NSTextAlignmentCenter;
        if (i >= 6) m.hidden = YES; // extras have no tile; shown only when selected
        [sMetrics addObject:m];
        // English fallback names until the localized words are pushed from Go.
        _simpleNames[i]  = [(i < 6 ? names[i] : extraNames[i - 6]) copy];
        _simpleValues[i] = nil;
        _simpleEmojis[i] = [kSimpleMetricEmojis[i] copy];
    }
    _simpleMetricLines = [sMetrics copy];   // -copy returns an owned +1 object

    _simpleAQILine = [subLbl(@"", 10) retain]; // subLbl is autoreleased → retain

    _simpleAQILine.alignment = NSTextAlignmentCenter;
    _simpleAQILine.hidden = YES;

    NSMutableArray *sPoll = [NSMutableArray array];
    for (int i = 0; i < kPollSlots; i++) {
        NSTextField *p = subLbl(@"", 10);
        p.alignment = NSTextAlignmentCenter;
        p.hidden = YES;
        [sPoll addObject:p];
    }
    _simplePollLines = [sPoll copy];        // -copy returns an owned +1 object

    // ── Health & Air Quality Panel (lazy-shown in WWViewModeHealth) ───────────
    _healthPanel = [[WWHealthPanelView alloc] initWithCity:city region:region];

    // ── Error label ───────────────────────────────────────────────────────────
    _errorLbl = lbl(@"⚠ Fetch error", 11, NO);
    _errorLbl.textColor = [NSColor colorWithRed:1.0 green:0.53 blue:0.53 alpha:1.0];
    _errorLbl.hidden = YES;

    // ── Root stack ────────────────────────────────────────────────────────────
    // Populated by applyLayoutMode: which arranges children for enhanced (wide,
    // horizontal) or simple (narrow, vertical) view. Default: enhanced.
    _rootStack = [[NSStackView alloc] initWithFrame:NSZeroRect];
    _rootStack.translatesAutoresizingMaskIntoConstraints = NO;
    [self addSubview:_rootStack];

    [NSLayoutConstraint activateConstraints:@[
        [_rootStack.leadingAnchor  constraintEqualToAnchor:self.leadingAnchor],
        [_rootStack.trailingAnchor constraintEqualToAnchor:self.trailingAnchor],
        [_rootStack.topAnchor      constraintEqualToAnchor:self.topAnchor],
        [_rootStack.bottomAnchor   constraintEqualToAnchor:self.bottomAnchor],
    ]];

    [self applyLayoutMode:WWViewModeEnhanced];

    return self;
}

// applyLayoutMode rearranges the card's children for the requested view mode.
// Enhanced (WWViewModeEnhanced): wide horizontal — icon+info on the left, a 3×2 boxed
//   metrics grid on the right, boxed air-quality row below. Cards stack
//   vertically (one city under another) in the container.
// Simple (WWViewModeSimple): narrow vertical column — city, icon, big temp,
//   description, then compact plain-text metric lines and pollutant lines, then
//   time/date. Cards sit side by side in the container. ~178 px wide.
// Health (WWViewModeHealth): wide environmental HUD — compact weather header,
//   human body pollution-impact illustration on the left, pollutant severity bars
//   and health profiles on the right. Cards stack vertically.
- (void)applyLayoutMode:(WWViewMode)mode {
    // Idempotent: skip the (destructive) rebuild if the mode is unchanged and
    // already applied once. relayoutCards calls this on every layout pass.
    if (_layoutApplied && _viewMode == mode) return;
    _viewMode = mode;
    _simpleMode = (mode == WWViewModeSimple);
    _layoutApplied = YES;

    // Detach everything from the root stack first.
    for (NSView *v in [_rootStack.arrangedSubviews copy]) {
        [_rootStack removeArrangedSubview:v];
        [v removeFromSuperview];
    }
    // Detach the metrics grid / left block from any prior parent stacks so we
    // can re-home them into the mode-specific arrangement.
    for (NSView *v in [_middle.arrangedSubviews copy]) {
        [_middle removeArrangedSubview:v];
        [v removeFromSuperview];
    }
    for (NSView *v in [_headerRow.arrangedSubviews copy]) {
        [_headerRow removeArrangedSubview:v];
        [v removeFromSuperview];
    }

    if (mode == WWViewModeHealth) {
        [_tickerView stopScrolling];
        [_simpleIconRow setViews:@[] inGravity:NSStackViewGravityLeading];

        [_rootStack setViews:@[_healthPanel, _errorLbl]
                   inGravity:NSStackViewGravityLeading];
        _rootStack.orientation = NSUserInterfaceLayoutOrientationVertical;
        _rootStack.alignment   = NSLayoutAttributeLeading;
        _rootStack.spacing = 6;
        [_rootStack setEdgeInsets:NSEdgeInsetsMake(12, 14, 12, 14)];
    } else if (mode == WWViewModeEnhanced) {
        [_simpleIconRow setViews:@[] inGravity:NSStackViewGravityLeading];
        // Enhanced: metrics as a 3×2 grid beside the icon/info block.
        _leftBlock.orientation = NSUserInterfaceLayoutOrientationHorizontal;
        _leftBlock.alignment   = NSLayoutAttributeCenterY;
        _infoCol.alignment = NSLayoutAttributeCenterX;

        _cityLbl.alignment = NSTextAlignmentLeft;
        _timeLbl.alignment = NSTextAlignmentCenter;
        _dateLbl.alignment = NSTextAlignmentCenter;
        _tempLbl.alignment = NSTextAlignmentCenter;
        _descLbl.alignment = NSTextAlignmentCenter;

        [_headerRow setViews:@[_cityLbl, _tickerView]
                   inGravity:NSStackViewGravityLeading];

        // Restore the info column to its full enhanced set (time/date/temp/pill/desc).
        [_infoCol setViews:@[_timeLbl, _dateLbl, _tempLbl, _feelsPill, _descLbl]
                 inGravity:NSStackViewGravityLeading];
        // Icon sits in a taller wrapper, pinned to the top, so it renders ~10pt above centre.
        NSView *iconWrap = [[[NSView alloc] init] autorelease];
        iconWrap.translatesAutoresizingMaskIntoConstraints = NO;
        [iconWrap addSubview:_iconView];
        [NSLayoutConstraint activateConstraints:@[
            [iconWrap.widthAnchor  constraintEqualToConstant:90],
            [iconWrap.heightAnchor constraintEqualToConstant:110],
            [_iconView.topAnchor     constraintEqualToAnchor:iconWrap.topAnchor],
            [_iconView.leadingAnchor constraintEqualToAnchor:iconWrap.leadingAnchor],
        ]];
        [_leftBlock setViews:@[iconWrap, _infoCol]
                   inGravity:NSStackViewGravityLeading];

        [_middle setViews:@[_leftBlock, _metricsGrid]
                inGravity:NSStackViewGravityLeading];
        _middle.orientation = NSUserInterfaceLayoutOrientationHorizontal;
        _middle.alignment = NSLayoutAttributeCenterY;
        _middle.spacing = 4;

        _airRow.alignment = NSLayoutAttributeTop;
        [self updateAirRowVisibility];

        [_rootStack setViews:@[_headerRow, _middle, _airRow, _errorLbl]
                   inGravity:NSStackViewGravityLeading];
        _rootStack.orientation = NSUserInterfaceLayoutOrientationVertical;
        _rootStack.alignment   = NSLayoutAttributeLeading;
        _rootStack.spacing = 8;
        [_rootStack setEdgeInsets:NSEdgeInsetsMake(12, 14, 12, 14)];
    } else {
        [_tickerView stopScrolling];
        [self setupFeelsLike];
        [_simpleIconRow setViews:@[_iconView, _feelsLikeBox]
                       inGravity:NSStackViewGravityLeading];
        // Simple: single centered column (classic widget), matching the GTK
        // simple view field order exactly:
        //   city → icon → time → date → temp → description →
        //   humidity / wind / wind-gust / dew-point / pressure / UV →
        //   AQI → pollutant lines → error.
        // Uses the dedicated simple-mode text labels (no boxes).
        NSMutableArray *views = [NSMutableArray array];
        [views addObject:_cityLbl];
        [views addObject:_simpleIconRow];
        [views addObject:_timeLbl];
        [views addObject:_dateLbl];
        [views addObject:_tempLbl];
        [views addObject:_descLbl];
        for (int i = 0; i < 6; i++) {
            _simpleMetricLines[i].hidden = _metricTiles[i].hidden;
        }
        [views addObjectsFromArray:_simpleMetricLines];
        [views addObject:_simpleAQILine];
        [views addObjectsFromArray:_simplePollLines];
        [views addObject:_errorLbl];

        _cityLbl.alignment = NSTextAlignmentCenter;
        _tempLbl.alignment = NSTextAlignmentCenter;
        _descLbl.alignment = NSTextAlignmentCenter;
        _timeLbl.alignment = NSTextAlignmentCenter;
        _dateLbl.alignment = NSTextAlignmentCenter;

        [_rootStack setViews:views inGravity:NSStackViewGravityLeading];
        _rootStack.orientation = NSUserInterfaceLayoutOrientationVertical;
        _rootStack.alignment   = NSLayoutAttributeCenterX;
        _rootStack.spacing = 4;
        [_rootStack setEdgeInsets:NSEdgeInsetsMake(12, 10, 12, 10)];
    }

    [self setNeedsLayout:YES];
}

- (void)dealloc {
    [_tickerView stopScrolling];
    [_tickerView release];
    [_headerRow release];
    [_feelsPill release];
    [_healthPanel release];
    [_lastFeelsLabel release];
    [_lastFeelsValue release];
    [_aqiBottomConstraint release];
    [_pollBottomConstraints release];
    for (int i = 0; i < kSimpleLineCount; i++) {
        [_simpleNames[i] release];
        [_simpleValues[i] release];
        [_simpleEmojis[i] release];
    }
    [super dealloc];
}

- (void)updateMetricTileWidths {
    CGFloat maxW = 104;
    for (int i = 0; i < 6; i++) {
        CGFloat w = _metricTiles[i].fittingSize.width;
        if (w > maxW) maxW = w;
    }
    for (NSInteger col = 0; col < _metricsGrid.numberOfColumns; col++) {
        [_metricsGrid columnAtIndex:col].width = maxW;
    }
}

- (void)setupFeelsLike {
    if (_feelsLikeBox) return;

    _feelsLikeThermIcon = [[NSImageView alloc] init];
    _feelsLikeThermIcon.imageScaling = NSImageScaleProportionallyUpOrDown;
    _feelsLikeThermIcon.translatesAutoresizingMaskIntoConstraints = NO;
    [NSLayoutConstraint activateConstraints:@[
        [_feelsLikeThermIcon.widthAnchor constraintEqualToConstant:20],
        [_feelsLikeThermIcon.heightAnchor constraintEqualToConstant:36],
    ]];

    _feelsLikeLabel = [[WWVerticalLabel alloc] initWithText:@"Feels Like"
        color:wwFeelsBlue() size:9];
    _feelsLikeText = lbl(@"--", 16, YES);
    _feelsLikeText.alignment = NSTextAlignmentCenter;

    NSStackView *header = [NSStackView stackViewWithViews:@[
        _feelsLikeThermIcon, _feelsLikeLabel
    ]];
    header.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    header.alignment = NSLayoutAttributeCenterY;
    header.spacing = 2;
    header.translatesAutoresizingMaskIntoConstraints = NO;

    _feelsLikeBox = [NSStackView stackViewWithViews:@[header, _feelsLikeText]];
    _feelsLikeBox.orientation = NSUserInterfaceLayoutOrientationVertical;
    _feelsLikeBox.alignment = NSLayoutAttributeCenterX;
    _feelsLikeBox.spacing = 1;
    _feelsLikeBox.translatesAutoresizingMaskIntoConstraints = NO;

    _simpleIconRow = [NSStackView stackViewWithViews:@[]];
    _simpleIconRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    _simpleIconRow.alignment = NSLayoutAttributeCenterY;
    _simpleIconRow.spacing = 4;
    _simpleIconRow.translatesAutoresizingMaskIntoConstraints = NO;
}

// refreshSimpleMetricLine re-renders simple-mode metric line i as
// "emoji name value" (matching GTK/Fyne). No-op until a value has arrived.
- (void)refreshSimpleMetricLine:(int)i {
    if (i < 0 || i >= kSimpleLineCount) return;
    NSString *v = _simpleValues[i];
    if (v.length == 0) return;
    NSString *n = _simpleNames[i];
    NSString *e = _simpleEmojis[i] ?: kSimpleMetricEmojis[i];
    _simpleMetricLines[i].stringValue = n.length
        ? [NSString stringWithFormat:@"%@ %@ %@", e, n, v]
        : [NSString stringWithFormat:@"%@ %@", e, v];
}

- (void)setMetricTileAt:(int)index emoji:(NSString *)emoji name:(NSString *)name value:(NSString *)value visible:(BOOL)visible {
    if (index < 0 || index >= kSimpleLineCount) return;
    // Indices 6..10 are simple-only extras: they drive just the text line.
    WWMetricTile *tile = index < 6 ? _metricTiles[index] : nil;
    NSTextField *line = _simpleMetricLines[index];
    if (!visible) {
        tile.hidden = YES;
        line.hidden = YES;
        return;
    }
    if (emoji.length > 0) {
        tile.emojiLbl.stringValue = emoji;
        wwSetStr(&_simpleEmojis[index], emoji);
    }
    if (name.length > 0) {
        tile.nameLbl.stringValue = name;
        wwSetStr(&_simpleNames[index], name);
    }
    if (value.length > 0) {
        tile.valueLbl.stringValue = value;
        wwSetStr(&_simpleValues[index], value);
    }
    tile.hidden = NO;
    [self refreshSimpleMetricLine:index];
    if (_simpleMode) {
        line.hidden = NO;
    }
    if (tile) [self updateMetricTileWidths];
}

// ── Background image loading ──────────────────────────────────────────────────

- (void)setNoBackground:(BOOL)noBg {
    _noBackground = noBg;
    _bgImageLayer.hidden = noBg;
    _bgOverlayLayer.hidden = noBg;
    if (noBg) {
        // Thin rounded border to visually frame each city panel against desktop
        // (matches ui-gtk / ui-windows 1px stroke, RGBA{255, 255, 255, 100}).
        self.layer.borderWidth = 1.0;
        self.layer.borderColor = [NSColor colorWithWhite:1.0 alpha:100.0 / 255.0].CGColor;
    } else {
        self.layer.borderWidth = 0.0;
        self.layer.borderColor = nil;
    }
}

- (void)loadBackground:(BOOL)night {
    if (night == _isNight && _bgImageLayer.contents != nil) {
        if (_noBackground) {
            _bgImageLayer.hidden = YES;
            _bgOverlayLayer.hidden = YES;
            self.layer.borderWidth = 1.0;
            self.layer.borderColor = [NSColor colorWithWhite:1.0 alpha:100.0 / 255.0].CGColor;
        }
        return;
    }
    _isNight = night;
    NSString *name = night ? @"night" : @"day";

    // Try app bundle first.
    NSString *path = [[NSBundle mainBundle] pathForResource:name ofType:@"jpg"
                                                inDirectory:@"backgrounds"];
    if (!path) {
        // Dev build: look alongside executable.
        NSString *exeDir = [NSBundle mainBundle].executablePath.stringByDeletingLastPathComponent;
        path = [[exeDir stringByAppendingPathComponent:
                 [NSString stringWithFormat:@"assets/backgrounds/%@.jpg", name]]
                stringByStandardizingPath];
    }
    if (path) {
        NSImage *img = [[NSImage alloc] initWithContentsOfFile:path];
        if (img) {
            // Convert NSImage to CGImageRef for the CALayer.
            NSSize sz = img.size;
            CGRect r = CGRectMake(0, 0, sz.width, sz.height);
            _bgImageLayer.contents = (__bridge id)[img CGImageForProposedRect:&r context:nil hints:nil];
        }
    }
    if (_noBackground) {
        _bgImageLayer.hidden = YES;
        _bgOverlayLayer.hidden = YES;
        self.layer.borderWidth = 1.0;
        self.layer.borderColor = [NSColor colorWithWhite:1.0 alpha:100.0 / 255.0].CGColor;
    }
}

// ── Data update ───────────────────────────────────────────────────────────────

- (void)applyIconNS:(NSString *)iconPath {
    if (iconPath.length == 0) return;
    NSImage *img = [[[NSImage alloc] initWithContentsOfFile:iconPath] autorelease];
    if (img) {
        _iconView.image = img;
        _healthPanel.iconView.image = img;
    }
}

- (void)updateWithIconNS:(NSString *)iconPath
    city:(NSString *)city time:(NSString *)timeStr date:(NSString *)dateStr
    temp:(NSString *)tempStr desc:(NSString *)descStr
    humid:(NSString *)humidStr wind:(NSString *)windStr
    windGust:(NSString *)windGustStr dewPt:(NSString *)dewPtStr
    press:(NSString *)pressStr uv:(NSString *)uvStr
    isNight:(BOOL)night opacity:(double)opacity
{
    [self loadBackground:night];

    // Overlay alpha: darker when more opaque so cards pop against desktop.
    CGFloat overlayAlpha = 0.45 + (1.0 - (CGFloat)opacity) * 0.25;
    _bgOverlayLayer.backgroundColor =
        [NSColor colorWithRed:0 green:0 blue:0 alpha:overlayAlpha].CGColor;
    if (_noBackground) {
        _bgImageLayer.hidden = YES;
        _bgOverlayLayer.hidden = YES;
        self.layer.borderWidth = 1.0;
        self.layer.borderColor = [NSColor colorWithWhite:1.0 alpha:100.0 / 255.0].CGColor;
    }

    // Set label only when the string is non-nil/non-empty (nil means "keep
    // current", so the live clock isn't wiped by a weather-only update).
    void (^set)(NSTextField *, NSString *) = ^(NSTextField *f, NSString *s) {
        if (s.length > 0) f.stringValue = s;
    };

    set(_cityLbl,             city);
    set(_timeLbl,             timeStr);
    set(_dateLbl,             dateStr);
    set(_tempLbl,             tempStr);
    set(_descLbl,             descStr);
    // Keep the Health panel's compact weather header in sync (without seconds).
    set(_healthPanel.cityLbl, city);
    if (timeStr.length > 0) {
        // Strip ":SS" from "HH:MM:SS" or "HH:MM:SS AM/PM" for Health view.
        NSRange firstColon = [timeStr rangeOfString:@":"];
        NSString *shortTime = timeStr;
        if (firstColon.location != NSNotFound) {
            NSUInteger searchStart = NSMaxRange(firstColon);
            if (searchStart < timeStr.length) {
                NSRange secondColon = [timeStr rangeOfString:@":"
                                                     options:0
                                                       range:NSMakeRange(searchStart, timeStr.length - searchStart)];
                if (secondColon.location != NSNotFound) {
                    NSUInteger cutEnd = MIN(secondColon.location + 3, timeStr.length);
                    shortTime = [timeStr stringByReplacingCharactersInRange:
                                 NSMakeRange(secondColon.location, cutEnd - secondColon.location)
                                                                 withString:@""];
                }
            }
        }
        _healthPanel.timeLbl.stringValue = shortTime;
    }
    set(_healthPanel.dateLbl, dateStr);
    set(_healthPanel.tempLbl, tempStr);
    // The simple-view forecast title is two lines ("Today's\nForecast").
    if (descStr.length > 0) {
        _descLbl.maximumNumberOfLines = [descStr containsString:@"\n"] ? 2 : 1;
    }

    // Enhanced boxed tiles.
    set(_metricTiles[0].valueLbl, humidStr);
    set(_metricTiles[1].valueLbl, windStr);
    set(_metricTiles[2].valueLbl, windGustStr);
    set(_metricTiles[3].valueLbl, dewPtStr);
    set(_metricTiles[4].valueLbl, pressStr);
    set(_metricTiles[5].valueLbl, uvStr);
    [self updateMetricTileWidths];

    // Simple-mode plain-text lines: "emoji name value" with the localized
    // metric name (matches the GTK / Fyne simple views). Only update when a
    // value is provided (clock-only refreshes pass empty weather strings).
    NSString *vals[6] = { humidStr, windStr, windGustStr, dewPtStr, pressStr, uvStr };
    for (int i = 0; i < 6; i++) {
        if (vals[i].length > 0) {
            wwSetStr(&_simpleValues[i], vals[i]);
            [self refreshSimpleMetricLine:i];
        }
    }

    [self applyIconNS:iconPath];
}

- (void)setFeelsLikeNS:(NSString *)value label:(NSString *)label iconPath:(NSString *)iconPath {
    if (iconPath.length > 0) {
        NSImage *img = simpleIconLineImage(iconPath);
        if (img) {
            _feelsLikeThermIcon.image = img;
            _feelsPill.iconView.image = img;
        }
    }
    if (label.length > 0) {
        wwSetStr(&_lastFeelsLabel, label);
        if (_feelsLikeLabel) {
            _feelsLikeLabel.text = [label stringByReplacingOccurrencesOfString:@" " withString:@""];
        }
    }
    if (value.length > 0) {
        wwSetStr(&_lastFeelsValue, value);
        if (_feelsLikeText) {
            _feelsLikeText.stringValue = value;
        }
    }
    NSString *pillText = [NSString stringWithFormat:@"%@ %@", _lastFeelsLabel ?: @"", _lastFeelsValue ?: @""];
    _feelsPill.label.stringValue = [pillText stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
}

- (void)updateAirRowVisibility {
    BOOL hasAny = NO;
    if (!_aqiTile.hidden) {
        hasAny = YES;
        _aqiBottomConstraint.active = YES;
    } else {
        _aqiBottomConstraint.active = NO;
    }
    for (int i = 0; i < kPollSlots; i++) {
        WWAirTile *pt = _pollTiles[i];
        if (!pt.hidden) {
            hasAny = YES;
            _pollBottomConstraints[i].active = YES;
        } else {
            _pollBottomConstraints[i].active = NO;
        }
    }
    _airRow.hidden = !hasAny;
}

- (void)setAQINS:(NSString *)label iconPath:(NSString *)iconPath {
    NSString *s = label.length > 0 ? label : nil;
    if (s) {
        _aqiTile.valueLbl.stringValue = s;
        if (iconPath.length > 0) {
            NSImage *img = simpleIconLineImage(iconPath);
            if (img) _aqiTile.iconView.image = img;
        }
        _aqiTile.hidden = NO;
        // Simple-view line: inline icon + "AQI: value" (matches GTK simple view).
        // Use the localized AQI label when available (set via setMetricNames…).
        NSString *aqiWord = self.aqiName.length ? self.aqiName : @"AQI";
        CGFloat sz = _simpleAQILine.font ? _simpleAQILine.font.pointSize : 10;
        _simpleAQILine.attributedStringValue =
            simpleLineAttr(iconPath, [NSString stringWithFormat:@"%@: %@", aqiWord, s], sz);
        // Visibility in simple mode is governed by applyFieldMask/data; show it
        // here since AQI data just arrived.
        if (_simpleMode) _simpleAQILine.hidden = NO;
    } else {
        _aqiTile.hidden = YES;
        _simpleAQILine.hidden = YES;
    }
    [self updateAirRowVisibility];
}

// Pollutant slot names for the simple-mode text lines (index matches slot).
static NSString *pollSlotName(int slot) {
    switch (slot) {
        case 0: return @"CO";   case 1: return @"NO";
        case 2: return @"NO₂";  case 3: return @"O₃";
        case 4: return @"SO₂";  case 5: return @"NH₃";
        case 6: return @"PM2.5"; case 7: return @"PM10";
    }
    return @"";
}

- (void)setPollSlotNS:(int)slot iconPath:(NSString *)iconPath value:(NSString *)value {
    if (slot < 0 || slot >= kPollSlots) return;
    WWAirTile *tile = _pollTiles[slot];
    NSTextField *line = _simplePollLines[slot];
    if (value.length > 0) {
        tile.valueLbl.stringValue = value;
        if (iconPath.length > 0) {
            NSImage *img = simpleIconLineImage(iconPath); // cached, autoreleased
            if (img) tile.iconView.image = img;
        }
        tile.hidden = NO;
        // Simple-view line: inline icon + "NAME: value" (matches GTK simple view).
        CGFloat sz = line.font ? line.font.pointSize : 10;
        line.attributedStringValue =
            simpleLineAttr(iconPath, [NSString stringWithFormat:@"%@: %@", pollSlotName(slot), value], sz);
        if (_simpleMode) line.hidden = NO;
    } else {
        tile.hidden = YES;
        line.hidden = YES;
    }
    [self updateAirRowVisibility];
}

// setMetricNamesHumidity:... updates the localized NAME labels on the enhanced
// metric tiles AND the simple-mode metric lines, and stores the short AQI word
// used by the simple-view AQI line. The metric VALUES arrive separately via
// updateCardData; this only refreshes the label words so they follow the
// chosen UI language. (The enhanced AQI tile's full localized name is set via
// setPollutantName:slot:-1.)
- (void)setMetricNamesHumidity:(NSString *)humid wind:(NSString *)wind
    windGust:(NSString *)gust dewPoint:(NSString *)dew pressure:(NSString *)press
    uvIndex:(NSString *)uv aqi:(NSString *)aqi {
    NSString *names[6] = { humid, wind, gust, dew, press, uv };
    for (int i = 0; i < 6; i++) {
        if (names[i].length == 0) continue;
        _metricTiles[i].nameLbl.stringValue = names[i];
        wwSetStr(&_simpleNames[i], names[i]);
        [self refreshSimpleMetricLine:i];
    }
    [self updateMetricTileWidths];
    if (aqi.length) {
        self.aqiName = aqi;
    }
}

// setPollutantName:slot: sets the localized NAME label on an enhanced air
// tile. slot -1 = AQI tile, 0..7 = pollutant tiles (CO NO NO2 O3 SO2 NH3
// PM2.5 PM10). Mirrors the GTK/Fyne enhanced views, which label air tiles with
// weather.PollutionMetricName (e.g. "Air Quality Index", "一氧化碳").
- (void)setPollutantName:(NSString *)name slot:(int)slot {
    if (name.length == 0) return;
    if (slot < 0) {
        _aqiTile.nameLbl.stringValue = name;
        return;
    }
    if (slot >= kPollSlots) return;
    _pollTiles[slot].nameLbl.stringValue = name;
}

- (void)applyFieldMask:(DFMask)mask {
    _cityLbl.hidden            = !(mask & DFCity);
    _iconView.hidden           = !(mask & DFIcon);
    _tempLbl.hidden            = !(mask & DFTemp);
    _feelsLikeBox.hidden       = !(mask & DFTemp);
    _feelsPill.hidden          = !(mask & DFTemp);
    _descLbl.hidden            = !(mask & DFDesc);
    _timeLbl.hidden            = !(mask & DFTime);
    _dateLbl.hidden            = !(mask & DFDate);
}

// showError:text: shows/hides the error label. text is the (localized) message
// supplied by Go; when empty the previous text is kept.
- (void)showError:(BOOL)visible text:(NSString *)text {
    if (text.length > 0) _errorLbl.stringValue = text;
    _errorLbl.hidden = !visible;
}

- (void)setTickerJSON:(NSString *)json {
    if (_viewMode != WWViewModeEnhanced) {
        [_tickerView updateWithJSON:@""];
        return;
    }
    [_tickerView updateWithJSON:json];
}

- (void)setHealthJSON:(NSString *)json {
    [_healthPanel updateWithHealthJSON:json];
}

- (void)applyFontSizes:(CGFloat)cityTime temp:(CGFloat)temp cond:(CGFloat)cond {
    _cityLbl.font = [NSFont boldSystemFontOfSize:cityTime > 0 ? cityTime : 14];
    _timeLbl.font = [NSFont boldSystemFontOfSize:cityTime > 0 ? cityTime * 1.4 : 20];
    _dateLbl.font = [NSFont systemFontOfSize:cond > 0 ? cond : 11];
    _tempLbl.font = [NSFont boldSystemFontOfSize:temp > 0 ? temp : 32];
    CGFloat condSize = cond > 0 ? cond : 11;
    NSFont *descBase = [NSFont systemFontOfSize:condSize];
    NSFont *descItalic = [[NSFontManager sharedFontManager] convertFont:descBase toHaveTrait:NSItalicFontMask];
    _descLbl.font = descItalic ? descItalic : descBase;
    _feelsPill.label.font = [NSFont boldSystemFontOfSize:cond > 0 ? cond : 11];
    [_tickerView setTickerFontSize:cond > 0 ? cond : 11];

    CGFloat lineSize = cond > 0 ? cond : 10;
    for (NSTextField *l in _simpleMetricLines) l.font = [NSFont systemFontOfSize:lineSize];
    _simpleAQILine.font = [NSFont systemFontOfSize:lineSize];
    for (NSTextField *l in _simplePollLines) l.font = [NSFont systemFontOfSize:lineSize];
}

@end


// ── Container helpers ─────────────────────────────────────────────────────────

static NSArray<WWCityCardView *> *allCards(NSView *container) {
    NSMutableArray *out = [NSMutableArray array];
    for (NSView *v in container.subviews)
        if ([v isKindOfClass:[WWCityCardView class]])
            [out addObject:(WWCityCardView *)v];
    return out;
}

// measuredHeight sets the card to its target width, forces a layout pass, then
// returns the height its Auto Layout content needs. Width must be fixed first
// or the wrapping metrics grid reports the wrong height.
static CGFloat measuredHeight(WWCityCardView *card, CGFloat width) {
    NSRect f = card.frame;
    f.size.width = width;
    card.frame = f;
    [card layoutSubtreeIfNeeded];
    CGFloat h = card.fittingSize.height;
    if (h < 40) h = 200; // sane fallback if Auto Layout hasn't resolved yet
    return h;
}

static void relayoutCards(NSView *container, WWViewMode mode, int count) {
    NSArray<WWCityCardView *> *cards = allCards(container);
    if (!cards.count) return;

    // Ensure each card's internal arrangement matches the requested mode.
    for (WWCityCardView *card in cards) {
        [card applyLayoutMode:mode];
    }

    CGFloat containerH = container.bounds.size.height;

    if (mode != WWViewModeSimple) {
        // Enhanced & Health: stack vertically. NSView is bottom-left origin,
        // so place the first card at the TOP (highest y) and work downward.
        CGFloat cardW = (mode == WWViewModeHealth) ? kHealthCardW : kEnhancedCardW;
        CGFloat y = containerH - kCardPad;
        for (WWCityCardView *card in cards) {
            CGFloat h = measuredHeight(card, cardW);
            y -= h;
            card.frame = NSMakeRect(kCardPad, y, cardW, h);
            y -= kCardGap;
        }
    } else {
        // Simple: side by side. Pin to top.
        CGFloat x = kCardPad;
        for (WWCityCardView *card in cards) {
            CGFloat h = measuredHeight(card, kSimpleCardW);
            card.frame = NSMakeRect(x, containerH - kCardPad - h, kSimpleCardW, h);
            x += kSimpleCardW + kCardGap;
        }
    }
}

static NSSize containerFitSize(NSView *container, WWViewMode mode) {
    NSArray<WWCityCardView *> *cards = allCards(container);
    CGFloat stackedW = (mode == WWViewModeHealth) ? kHealthCardW : kEnhancedCardW;
    if (!cards.count) return NSMakeSize(stackedW + kCardPad * 2, 300);

    // Ensure each card's layout mode matches before measuring fittingSize.
    for (WWCityCardView *card in cards) {
        [card applyLayoutMode:mode];
    }

    if (mode != WWViewModeSimple) {
        CGFloat h = kCardPad;
        for (WWCityCardView *card in cards) {
            h += measuredHeight(card, stackedW) + kCardGap;
        }
        return NSMakeSize(stackedW + kCardPad * 2, h - kCardGap + kCardPad);
    } else {
        CGFloat maxH = 0;
        NSInteger n = 0;
        for (WWCityCardView *card in cards) {
            maxH = MAX(maxH, measuredHeight(card, kSimpleCardW));
            n++;
        }
        CGFloat w = kCardPad + n * (kSimpleCardW + kCardGap) - kCardGap + kCardPad;
        return NSMakeSize(w, maxH + kCardPad * 2);
    }
}


// ── Public C API ──────────────────────────────────────────────────────────────

uintptr_t addCityCard(uintptr_t containerHandle, const char *city, const char *region) {
    __block uintptr_t handle = 0;
    run_on_main(^{
        NSView *container = (__bridge NSView *)(void *)containerHandle;
        NSString *c = [NSString stringWithUTF8String:city   ?: ""];
        NSString *r = [NSString stringWithUTF8String:region ?: ""];
        WWCityCardView *card = [[WWCityCardView alloc] initWithCity:c region:r];
        [container addSubview:card];
        CFRetain((__bridge CFTypeRef)card);
        handle = (uintptr_t)(__bridge void *)card;
    });
    return handle;
}

void removeAllCards(uintptr_t containerHandle) {
    // run_on_main (inline on main thread) so that when buildCards calls
    // removeAllCards then addCityCard, the ordering is preserved. Using
    // dispatch_async here would queue the removal to run AFTER the inline
    // addCityCard calls, wiping out freshly-added cards once the run loop starts.
    run_on_main(^{
        s_tickerStaggerCounter = 0;
        NSView *container = (__bridge NSView *)(void *)containerHandle;
        for (NSView *v in [container.subviews copy]) {
            if ([v isKindOfClass:[WWCityCardView class]]) {
                WWCityCardView *card = (WWCityCardView *)v;
                [card.tickerView stopScrolling];
                [card removeFromSuperview];
                CFRelease((__bridge CFTypeRef)card);
            }
        }
    });
}

// nsFromC converts a C string to an NSString, or nil if the C string is NULL
// or empty. The conversion COPIES the bytes, which is essential: these C
// functions are called from Go with strings that Go frees immediately after
// the call returns (defer C.free). We must copy synchronously — before the
// dispatch_async block runs — or the block reads freed/garbage memory.
static NSString *nsFromC(const char *s) {
    if (!s || !*s) return nil;
    return [NSString stringWithUTF8String:s];
}

void updateCardData(
    uintptr_t cardHandle,
    const char *iconPath, const char *city,
    const char *timeStr,  const char *dateStr,
    const char *tempStr,  const char *descStr,
    const char *humidStr, const char *windStr,
    const char *windGustStr, const char *dewPtStr,
    const char *pressStr, const char *uvStr,
    int isNight, double opacity
) {
    // Copy all C strings into NSStrings NOW, synchronously, before the async
    // block. Go frees the C strings as soon as this function returns.
    NSString *nIcon  = nsFromC(iconPath);
    NSString *nCity  = nsFromC(city);
    NSString *nTime  = nsFromC(timeStr);
    NSString *nDate  = nsFromC(dateStr);
    NSString *nTemp  = nsFromC(tempStr);
    NSString *nDesc  = nsFromC(descStr);
    NSString *nHumid = nsFromC(humidStr);
    NSString *nWind  = nsFromC(windStr);
    NSString *nGust  = nsFromC(windGustStr);
    NSString *nDew   = nsFromC(dewPtStr);
    NSString *nPress = nsFromC(pressStr);
    NSString *nUV    = nsFromC(uvStr);

    dispatch_async(dispatch_get_main_queue(), ^{
        WWCityCardView *card = (__bridge WWCityCardView *)(void *)cardHandle;
        [card updateWithIconNS:nIcon city:nCity time:nTime date:nDate
              temp:nTemp desc:nDesc
              humid:nHumid wind:nWind windGust:nGust
              dewPt:nDew press:nPress uv:nUV
              isNight:(BOOL)isNight opacity:opacity];
    });
}

void setCardFeelsLike(uintptr_t cardHandle, const char *iconPath, const char *label,
                      const char *value) {
    NSString *nIcon = nsFromC(iconPath);
    NSString *nLabel = nsFromC(label);
    NSString *nValue = nsFromC(value);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle
            setFeelsLikeNS:nValue label:nLabel iconPath:nIcon];
    });
}

// setCardMetricNames updates the localized NAME words on the enhanced metric
// tiles + the AQI label so they follow the chosen UI language. Values are sent
// separately via updateCardData. Strings are copied synchronously (Go frees
// them right after this returns).
void setCardMetricNames(uintptr_t cardHandle,
                        const char *humid, const char *wind, const char *windGust,
                        const char *dewPt, const char *pressure, const char *uvIndex,
                        const char *aqi) {
    NSString *nH = nsFromC(humid);
    NSString *nW = nsFromC(wind);
    NSString *nG = nsFromC(windGust);
    NSString *nD = nsFromC(dewPt);
    NSString *nP = nsFromC(pressure);
    NSString *nU = nsFromC(uvIndex);
    NSString *nA = nsFromC(aqi);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle
            setMetricNamesHumidity:nH wind:nW windGust:nG dewPoint:nD
                          pressure:nP uvIndex:nU aqi:nA];
    });
}

// setCardPollutantName sets the localized name on an enhanced air tile
// (slot -1 = AQI, 0..7 = pollutants). The string is copied synchronously.
void setCardPollutantName(uintptr_t cardHandle, int slot, const char *name) {
    NSString *nName = nsFromC(name);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle setPollutantName:nName slot:slot];
    });
}

void setCardDescTitle(uintptr_t cardHandle, int isTitle) {
    dispatch_async(dispatch_get_main_queue(), ^{
        WWCityCardView *card = (__bridge WWCityCardView *)(void *)cardHandle;
        card.descLbl.textColor = isTitle ? wwFeelsBlue() : [NSColor colorWithWhite:0.80 alpha:1.0];
    });
}
void updateCardAQI(uintptr_t cardHandle, const char *iconPath, const char *label) {
    NSString *nLabel = nsFromC(label);
    NSString *nIcon  = nsFromC(iconPath);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle setAQINS:nLabel iconPath:nIcon];
    });
}

void updateCardPollutant(uintptr_t cardHandle, int slot,
                          const char *iconPath, const char *value) {
    NSString *nIcon  = nsFromC(iconPath);
    NSString *nValue = nsFromC(value);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle
            setPollSlotNS:slot iconPath:nIcon value:nValue];
    });
}

void updateCardTicker(uintptr_t cardHandle, const char *itemsJSON) {
    NSString *nJSON = nsFromC(itemsJSON);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle setTickerJSON:nJSON];
    });
}

void updateCardHealth(uintptr_t cardHandle, const char *healthJSON) {
    NSString *nJSON = nsFromC(healthJSON);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle setHealthJSON:nJSON];
    });
}

void setCardFieldVisibility(uintptr_t cardHandle, unsigned int fieldMask) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle
            applyFieldMask:(DFMask)fieldMask];
    });
}

void setContainerLayout(uintptr_t containerHandle, int mode, int cardCount) {
    run_on_main(^{
        NSView *c = (__bridge NSView *)(void *)containerHandle;
        relayoutCards(c, (WWViewMode)mode, cardCount);
    });
}

void resizeWindowToContainer(uintptr_t winHandle, uintptr_t containerHandle,
                              int mode, int cardCount) {
    run_on_main(^{
        NSWindow *w = (__bridge NSWindow *)(void *)winHandle;
        NSView *c   = (__bridge NSView *)(void *)containerHandle;

        // 1. Compute the required size from card content.
        NSSize sz = containerFitSize(c, (WWViewMode)mode);

        // 2. Resize the window (keep top-left anchor), which resizes the
        //    content view / container to match.
        NSRect f = w.frame;
        CGFloat top = f.origin.y + f.size.height;
        f.size = sz;
        f.origin.y = top - sz.height;
        [w setFrame:f display:YES];
        c.frame = w.contentView.bounds;

        // 3. Now that the container has its final height, position the cards
        //    (relayoutCards reads container.bounds.height for top-anchoring).
        relayoutCards(c, (WWViewMode)mode, cardCount);
    });
}

void showCardError(uintptr_t cardHandle, int visible, const char *text) {
    NSString *nText = nsFromC(text); // copy now — Go frees it after return
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle
            showError:(BOOL)visible text:nText];
    });
}

void setCardFontSizes(uintptr_t cardHandle, int cityTime, int temp, int cond) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle
            applyFontSizes:(CGFloat)cityTime temp:(CGFloat)temp cond:(CGFloat)cond];
    });
}

void setCardMetricTile(uintptr_t cardHandle, int index, const char *emoji, const char *name, const char *value, int visible) {
    NSString *nEmoji = nsFromC(emoji);
    NSString *nName  = nsFromC(name);
    NSString *nValue = nsFromC(value);
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle
            setMetricTileAt:index emoji:nEmoji name:nName value:nValue visible:(BOOL)visible];
    });
}

// relayoutContainerAsync re-runs the card layout and window resize on the main
// thread ASYNCHRONOUSLY, so it executes AFTER any card-content updates that
// were already queued via dispatch_async (updateCardData / updateCardAQI /
// updateCardPollutant). This guarantees heights are measured against the final
// populated content — otherwise the relayout would run before the pollutant /
// AQI lines become visible and cards would clip their top content or overlap.
void relayoutContainerAsync(uintptr_t winHandle, uintptr_t containerHandle,
                            int mode, int cardCount) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSWindow *w = (__bridge NSWindow *)(void *)winHandle;
        NSView *c   = (__bridge NSView *)(void *)containerHandle;

        NSSize sz = containerFitSize(c, (WWViewMode)mode);
        NSRect f = w.frame;
        CGFloat top = f.origin.y + f.size.height;
        f.size = sz;
        f.origin.y = top - sz.height;
        [w setFrame:f display:YES];
        c.frame = w.contentView.bounds;

        relayoutCards(c, (WWViewMode)mode, cardCount);
    });
}

void setCardNoBackground(uintptr_t cardHandle, int noBg) {
    if (!cardHandle) return;
    dispatch_async(dispatch_get_main_queue(), ^{
        [(__bridge WWCityCardView *)(void *)cardHandle setNoBackground:(BOOL)noBg];
    });
}
