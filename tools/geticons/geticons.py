#!/usr/bin/env python3
"""geticons writes internal/gui/dcicons.go: Discord's own icons, read out of
the JavaScript of Discord's web app.

Discord draws its icons as React components, one per icon, each an <svg> on
a 24 by 24 grid of paths (and now and then circles and rectangles) filled in
currentColor. In the bundle each is exported by name, as

    n.d(t,{},{TextIcon:function(e){ ... (0,i.jsx)("path",{fill:...,
        fillRule:"evenodd",d:"M10.99 3.16..."}) ... }})

so the icons can be taken by the names Discord gives them. ICONS below says
which Linkcord name each one gets.

Usage, from the repository's root, with BUNDLE the folder of the web app's
.js files (Discord's /assets, as downloaded):

    python tools/geticons/geticons.py BUNDLE            write internal/gui/dcicons.go
    python tools/geticons/geticons.py BUNDLE -list [S]  list the icons, or those named with S
    python tools/geticons/geticons.py BUNDLE -show NAME print an icon's shapes as SVG paths
    python tools/geticons/geticons.py BUNDLE -find D    the icons with a path starting with D
    python tools/geticons/geticons.py BUNDLE -svg DIR   every icon as DIR/NAME.svg, to look at
"""

import os
import re
import shutil
import subprocess
import sys

# The icons Linkcord draws: its name (after dcIcon) and Discord's.
# Comments become comments in the Go file.
ICONS = [
    "Channels.",
    ("Text", "TextIcon"), ("TextLocked", "TextLockIcon"), ("Voice", "VoiceNormalIcon"),
    ("VoiceLocked", "VoiceLockIcon"), ("Announcements", "AnnouncementsIcon"),
    ("AnnouncementsLocked", "AnnouncementsLockIcon"), ("Rules", "BookCheckIcon"),
    ("Threads", "ThreadIcon"), ("Forum", "ForumIcon"),
    "The header, the title bar and the channel list.",
    ("Bell", "BellIcon"), ("BellSlash", "BellSlashIcon"), ("Pin", "PinIcon"), ("Members", "GroupIcon"),
    ("Inbox", "InboxIcon"), ("Help", "CircleQuestionIcon"), ("Search", "MagnifyingGlassIcon"),
    ("ArrowLeft", "ArrowSmallLeftIcon"), ("ArrowRight", "ArrowSmallRightIcon"), ("Download", "DownloadIcon"),
    ("Plus", "PlusLargeIcon"), ("Invite", "UserPlusIcon"), ("Gear", "SettingsIcon"),
    ("CreateChannel", "PlusMediumIcon"), ("Clyde", "ClydeIcon"), ("Chat", "ChatIcon"),
    ("Calendar", "CalendarIcon"), ("ChannelsRoles", "ChannelListMagnifyingGlassIcon"), ("Folder", "FolderIcon"),
    "Messages and their menus.",
    ("Reply", "ArrowAngleLeftUpIcon"), ("Forward", "ArrowAngleRightUpIcon"), ("More", "MoreHorizontalIcon"),
    ("AddReaction", "ReactionIcon"), ("Trash", "TrashIcon"), ("Copy", "CopyIcon"), ("Link", "LinkIcon"),
    ("MarkUnread", "ChatMarkUnreadIcon"), ("Attachment", "AttachmentIcon"), ("File", "FileIcon"),
    ("Eye", "EyeIcon"), ("ClockWarning", "ClockWarningIcon"), ("Clock", "ClockIcon"), ("At", "AtIcon"),
    ("User", "UserIcon"), ("LinkExternal", "LinkExternalSmallIcon"), ("Language", "LanguageIcon"),
    ("SendMessage", "SendMessageIcon"), ("Lock", "LockIcon"), ("Music", "MusicIcon"),
    "Arrows, checks and crosses.",
    ("ChevronDown", "ChevronSmallDownIcon"), ("ChevronUp", "ChevronSmallUpIcon"),
    ("ChevronLeft", "ChevronSmallLeftIcon"), ("ChevronRight", "ChevronSmallRightIcon"),
    ("Check", "CheckmarkLargeIcon"), ("CircleCheck", "CircleCheckIcon"), ("Close", "XSmallIcon"),
    "Friends and people.",
    ("Friends", "FriendsIcon"), ("UserCheck", "UserCheckIcon"), ("UserClock", "UserClockIcon"),
    ("Envelope", "EnvelopeIcon"),
    "Voice, calls and media.",
    ("Microphone", "MicrophoneIcon"), ("Headphones", "HeadphonesIcon"), ("PhoneCall", "PhoneCallIcon"),
    ("PhoneHangUp", "PhoneHangUpIcon"), ("Connection", "ConnectionFineIcon"), ("Video", "VideoIcon"),
    ("Screen", "ScreenIcon"), ("ScreenX", "ScreenXIcon"), ("Activities", "ActivitiesIcon"),
    ("Soundboard", "SoundboardIcon"), ("VoiceX", "VoiceXIcon"),
    ("Play", "PlayIcon"), ("Pause", "PauseIcon"), ("Stop", "StopIcon"), ("Retry", "RetryIcon"),
    ("FullscreenEnter", "FullscreenEnterIcon"), ("FullscreenExit", "FullscreenExitIcon"),
    ("WindowLaunch", "WindowLaunchIcon"), ("WindowReturn", "WindowReturnIcon"),
    ("ZoomIn", "MagnifyingGlassPlusIcon"), ("ZoomOut", "MagnifyingGlassMinusIcon"), ("Bug", "BugIcon"),
    "Platforms.",
    ("Desktop", "ScreenIcon"), ("Mobile", "MobilePhoneIcon"), ("Web", "GlobeEarthIcon"),
    "The server's menu.",
    ("Boost", "BoostGemIcon"), ("InvitePeople", "GroupPlusIcon"), ("ServerSettings", "SettingsIcon"),
    ("CreateChannelCircle", "CirclePlusIcon"), ("CreateCategory", "FolderPlusIcon"),
    ("CreateEvent", "CalendarPlusIcon"), ("AppDirectory", "AppsIcon"), ("Notifications", "BellIcon"),
    ("Privacy", "ShieldIcon"), ("EditProfile", "PencilIcon"), ("HideMuted", "EyeSlashIcon"),
    ("Report", "FlagIcon"), ("Leave", "DoorExitIcon"),
    "Server settings.",
    ("SetServerProfile", "UserIcon"), ("SetServerTag", "TagIcon"), ("SetEngagement", "FriendsIcon"),
    ("SetBoostPerks", "BoostGemIcon"), ("SetEmoji", "ReactionIcon"), ("SetStickers", "StickerIcon"),
    ("SetSoundboard", "SoundboardIcon"), ("SetMembers", "GroupIcon"), ("SetRoles", "BadgeIcon"),
    ("SetInvites", "UserPlusIcon"), ("SetAccess", "EnvelopeIcon"), ("SetIntegrations", "PuzzlePieceIcon"),
    ("SetAppDirectory", "AppsIcon"), ("SetSafety", "ShieldUserIcon"), ("SetAuditLog", "ClipboardListIcon"),
    ("SetBans", "DenyIcon"), ("SetAutoMod", "ModerationIcon"), ("SetCommunity", "ServerIcon"),
    ("SetTemplate", "ServerGridIcon"),
    "Channel settings.",
    ("ChanOverview", "CircleInformationIcon"), ("ChanPermissions", "TextLockIcon"), ("ChanDelete", "TrashIcon"),
    "User settings.",
    ("UserAccount", "UserIcon"), ("UserPrivacy", "ShieldLockIcon"), ("UserMsgPerms", "ChatShieldIcon"),
    ("UserNotifications", "BellIcon"), ("UserNitro", "NitroWheelIcon"), ("UserBoost", "BoostGemIcon"),
    ("UserSubscriptions", "SubscriptionIcon"), ("UserGifts", "GiftIcon"), ("UserBilling", "CreditCardIcon"),
    ("UserVoice", "MicrophoneIcon"), ("UserAppearance", "PaintPaletteIcon"),
    ("UserAccessibility", "AccessibilityIcon"), ("UserSystem", "KeyboardIcon"), ("UserLanguage", "LanguageIcon"),
    ("UserActivity", "UserPlatformIcon"), ("UserApps", "LinkIcon"), ("UserDev", "AngleBracketsIcon"),
    ("UserLogout", "DoorExitIcon"), ("UserEditProfile", "PencilIcon"),
    "Voice states, the user's card and panel.",
    ("StateMuted", "MicrophoneSlashIcon"), ("StateDeafened", "HeadphonesSlashIcon"), ("Clips", "ClipsIcon"),
    ("ID", "IdIcon"), ("Ribbon", "RibbonIcon"), ("Pencil", "PencilIcon"), ("UserCircle", "UserCircleIcon"),
    ("CirclePlus", "CirclePlusIcon"), ("ScreenArrow", "ScreenArrowIcon"), ("GameController", "GameControllerIcon"),
]


def read_bundle(folder):
    """The text of every .js file in folder, the largest first, so that a
    component in the main bundle wins over the same in a chunk."""
    files = [os.path.join(folder, f) for f in os.listdir(folder) if f.endswith(".js")]
    files.sort(key=lambda f: -os.path.getsize(f))
    for f in files:
        with open(f, encoding="utf-8", errors="replace") as fh:
            yield f, fh.read()


def match_brace(s, i):
    """The index just past the bracket closing the one at s[i], skipping
    strings."""
    open_c = s[i]
    close_c = {"{": "}", "(": ")", "[": "]"}[open_c]
    depth = 0
    n = len(s)
    while i < n:
        c = s[i]
        if c in "\"'`":
            q = c
            i += 1
            while i < n and s[i] != q:
                if s[i] == "\\":
                    i += 1
                i += 1
        elif c in "{([":
            depth += 1
        elif c in "})]":
            depth -= 1
            if depth == 0:
                return i + 1
        i += 1
    return n


COMPONENT = re.compile(r"[,{]([A-Z][A-Za-z0-9_]*Icon):function\((\w+)\)\{")
ELEMENT = re.compile(r"\(\"(path|circle|rect|ellipse|g|mask|clipPath|defs|line|polygon|polyline|use|image|linearGradient|radialGradient|foreignObject)\",\{")


def components(bundle):
    """Every icon component: name to the text of its function."""
    found = {}
    for _, text in bundle:
        for m in COMPONENT.finditer(text):
            name = m.group(1)
            if name in found:
                continue
            start = m.end() - 1
            end = match_brace(text, start)
            body = text[start:end]
            if '"svg"' not in body:
                continue
            found[name] = body
    return found


def attr(obj, key):
    """The value of key in a minified object literal, as text: a string's
    contents, or the expression up to the next comma at the same depth."""
    m = re.search(r"[{,]" + re.escape(key) + r":", obj)
    if not m:
        return None
    i = m.end()
    if obj[i] in "\"'":
        j = skip_string(obj, i)
        if obj[j] in ",}":
            return obj[i + 1 : j - 1]
    j = i
    depth = 0
    while j < len(obj):
        c = obj[j]
        if c in "\"'`":
            j = skip_string(obj, j)
            continue
        if c in "{([":
            depth += 1
        elif c in "})]":
            if depth == 0:
                break
            depth -= 1
        elif c == "," and depth == 0:
            break
        j += 1
    return obj[i:j]


def skip_string(s, i):
    q = s[i]
    i += 1
    while s[i] != q:
        if s[i] == "\\":
            i += 1
        i += 1
    return i + 1


def num(v):
    try:
        return float(v.strip('"'))
    except (TypeError, ValueError):
        return None


def fmt(v):
    s = ("%.3f" % v).rstrip("0").rstrip(".")
    return "0" if s == "-0" else s


class Icon:
    def __init__(self, name):
        self.name = name
        self.shapes = []  # (d, evenOdd)
        self.notes = []  # what could not be drawn as Discord does


def parse_component(name, body):
    """The shapes of an icon component, as SVG paths."""
    ic = Icon(name)
    # Which of the props is the main color and which the secondary, drawn
    # in transparent unless the caller gives one.
    color_var = None
    m = re.search(r"[{,]color:(\w+)=", body)
    if m:
        color_var = m.group(1)
    second_var = None
    m = re.search(r"[{,]secondaryColor:(\w+)=", body)
    if m:
        second_var = m.group(1)
    for m in ELEMENT.finditer(body):
        kind = m.group(1)
        obj = body[m.end() - 1 : match_brace(body, m.end() - 1)]
        if kind in ("g", "defs"):
            continue
        if kind in ("mask", "clipPath", "linearGradient", "radialGradient", "image", "use", "foreignObject"):
            ic.notes.append("has a " + kind)
            continue
        fill = attr(obj, "fill")
        stroke = attr(obj, "stroke")
        if second_var and fill and re.search(r"\b" + second_var + r"\b", fill) and not (color_var and re.search(r"\b" + color_var + r"\b", fill)):
            ic.notes.append("a shape in the secondary color, left out")
            continue
        if fill in ("none", "transparent") and not stroke:
            continue
        if stroke and stroke not in ("none",) and (fill in (None, "none")):
            ic.notes.append("a stroked " + kind + ", left out")
            continue
        if attr(obj, "transform"):
            ic.notes.append("a transformed " + kind + ", left out")
            continue
        even = attr(obj, "fillRule") == "evenodd"
        if kind == "path":
            d = attr(obj, "d")
            if d:
                ic.shapes.append((d, even))
        elif kind == "circle":
            cx, cy, r = num(attr(obj, "cx")), num(attr(obj, "cy")), num(attr(obj, "r"))
            if None in (cx, cy, r):
                ic.notes.append("a circle not read")
                continue
            ic.shapes.append((circle_path(cx, cy, r, r), even))
        elif kind == "ellipse":
            cx, cy = num(attr(obj, "cx")), num(attr(obj, "cy"))
            rx, ry = num(attr(obj, "rx")), num(attr(obj, "ry"))
            if None in (cx, cy, rx, ry):
                ic.notes.append("an ellipse not read")
                continue
            ic.shapes.append((circle_path(cx, cy, rx, ry), even))
        elif kind == "rect":
            x, y = num(attr(obj, "x") or "0"), num(attr(obj, "y") or "0")
            w, h = num(attr(obj, "width")), num(attr(obj, "height"))
            rx = attr(obj, "rx")
            rx = num(rx) if rx else 0
            if None in (x, y, w, h, rx):
                ic.notes.append("a rect not read")
                continue
            ic.shapes.append((rect_path(x, y, w, h, rx), even))
        else:
            ic.notes.append("a " + kind + ", left out")
    return ic


def circle_path(cx, cy, rx, ry):
    return "M%s %sa%s %s 0 1 0 %s 0a%s %s 0 1 0 %s 0Z" % (
        fmt(cx - rx), fmt(cy), fmt(rx), fmt(ry), fmt(2 * rx), fmt(rx), fmt(ry), fmt(-2 * rx))


def rect_path(x, y, w, h, r):
    if r <= 0:
        return "M%s %sh%sv%sh%sZ" % (fmt(x), fmt(y), fmt(w), fmt(h), fmt(-w))
    r = min(r, w / 2, h / 2)
    return ("M%s %sh%sa%s %s 0 0 1 %s %sv%sa%s %s 0 0 1 %s %sh%sa%s %s 0 0 1 %s %sv%sa%s %s 0 0 1 %s %sZ" % (
        fmt(x + r), fmt(y), fmt(w - 2 * r), fmt(r), fmt(r), fmt(r), fmt(r),
        fmt(h - 2 * r), fmt(r), fmt(r), fmt(-r), fmt(r),
        fmt(-(w - 2 * r)), fmt(r), fmt(r), fmt(-r), fmt(-r),
        fmt(-(h - 2 * r)), fmt(r), fmt(r), fmt(r), fmt(-r)))


def go_string(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'


def write_go(icons, path):
    out = []
    out.append("// Code generated from Discord's web app by tools/geticons/geticons.py; DO NOT EDIT.\n")
    out.append("\npackage gui\n")
    out.append("\n// Discord's icons, drawn on a 24 by 24 grid.\nvar (\n")
    first = {}
    for entry in ICONS:
        if isinstance(entry, str):
            out.append("\t// " + entry + "\n")
            continue
        go, dc = entry
        if dc in first:
            out.append("\tdcIcon%s = dcIcon%s // %s\n" % (go, first[dc], dc))
            continue
        first[dc] = go
        ic = icons[dc]
        out.append("\tdcIcon%s = &svgIcon{paths: []svgPath{ // %s\n" % (go, dc))
        for d, even in ic.shapes:
            out.append("\t\t{d: %s, evenOdd: %s},\n" % (go_string(d), "true" if even else "false"))
        out.append("\t}}\n")
    out.append(")\n")
    out.append("\n// dcIcons are all of them by name, for the tests.\nvar dcIcons = map[string]*svgIcon{\n")
    names = [e[0] for e in ICONS if not isinstance(e, str)]
    width = max(len(n) for n in names) + 3
    for n in names:
        key = go_string(n) + ":"
        out.append("\t%s%sdcIcon%s,\n" % (key, " " * (width - len(key)), n))
    out.append("}\n")
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        fh.write("".join(out))
    # gofmt lines up the names and the comments.
    gofmt = shutil.which("gofmt")
    if gofmt:
        subprocess.run([gofmt, "-w", path], check=True)
    else:
        print("gofmt not found: run gofmt -w " + path, file=sys.stderr)


def load(folder):
    comps = components(read_bundle(folder))
    return {name: parse_component(name, body) for name, body in comps.items()}


def main(argv):
    if len(argv) < 2:
        print(__doc__)
        return 2
    icons = load(argv[1])
    cmd = argv[2] if len(argv) > 2 else None
    arg = argv[3] if len(argv) > 3 else ""
    if cmd == "-list":
        for name in sorted(icons):
            if arg.lower() in name.lower():
                ic = icons[name]
                print(name, len(ic.shapes), "; ".join(ic.notes))
        return 0
    if cmd == "-show":
        ic = icons[arg]
        for d, even in ic.shapes:
            print(("evenodd " if even else "nonzero ") + d)
        for n in ic.notes:
            print("note:", n)
        return 0
    if cmd == "-find":
        for name in sorted(icons):
            for d, _ in icons[name].shapes:
                if d.startswith(arg):
                    print(name)
        return 0
    if cmd == "-svg":
        os.makedirs(arg, exist_ok=True)
        for name, ic in icons.items():
            with open(os.path.join(arg, name + ".svg"), "w", encoding="utf-8") as fh:
                fh.write('<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0 0 24 24">')
                for d, even in ic.shapes:
                    fh.write('<path fill="black" fill-rule="%s" d="%s"/>' % ("evenodd" if even else "nonzero", d))
                fh.write("</svg>\n")
        return 0
    missing = [dc for e in ICONS if not isinstance(e, str) for dc in [e[1]] if dc not in icons or not icons[dc].shapes]
    if missing:
        print("not in the bundle:", ", ".join(missing), file=sys.stderr)
        return 1
    for e in ICONS:
        if not isinstance(e, str) and icons[e[1]].notes:
            print("%s: %s" % (e[1], "; ".join(icons[e[1]].notes)), file=sys.stderr)
    write_go(icons, os.path.join("internal", "gui", "dcicons.go"))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
