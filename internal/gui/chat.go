package gui

import (
	"cmp"
	"context"
	"errors"
	"image"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/gateway"
	"github.com/ayn2op/arikawa/v3/state/store"
	"github.com/ayn2op/arikawa/v3/utils/handler"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
	"github.com/ayn2op/ningen/v3"
	"github.com/ayn2op/ningen/v3/states/read"
)

// Linkcord's icons are Discord's own, drawn where Discord draws them (see
// dcicons.go); iconHome is the chat of a voice channel, Discord's home
// button being Clyde.
var (
	iconVoice  = dcIconVoice
	iconLogout = dcIconLeave
	iconHome   = dcIconChat
	iconAttach = dcIconAttachment
	iconReply  = dcIconReply
	iconExpand = dcIconChevronDown
	iconFold   = dcIconChevronRight
)

// mustIcon is a Material icon, kept only for the few things of Linkcord's
// own that Discord has no icon for.
func mustIcon(data []byte) *svgIcon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(err)
	}
	return &svgIcon{mat: ic}
}

// icon lays out ic as a square of size in color c.
func icon(gtx layout.Context, ic *svgIcon, size unit.Dp, c colorT) layout.Dimensions {
	return ic.Layout(gtx, size, c)
}

type rowKind int

const (
	rowText rowKind = iota
	rowVoice
	rowCategory
	rowVoiceMember
	rowDM
	// rowHome is the friends or the message requests, at the top of the
	// direct messages.
	rowHome
	// rowGuildInfo is the boost goal, the events or the boosts, at the top
	// of a server's channels.
	rowGuildInfo
	// rowThread is a thread, under its channel.
	rowThread
)

// channelRow is a line of the channel column.
type channelRow struct {
	kind  rowKind
	ch    discord.Channel
	label string
	// user is who a voice member row stands for.
	user discord.UserID
	// vs is a voice member's voice state, for the mute and deafen icons.
	vs discord.VoiceState
	// avatar is the picture of a voice member, "" when it isn't known, and
	// live whether they share their screen.
	avatar string
	live   bool
}

type chatView struct {
	// askedMembers are the mentioned users whose member was asked for.
	askedMembers map[discord.UserID]bool
	// watch is the stream of someone else being watched.
	watch watchSet
	// cams are the cameras of the call as last drawn, by user.
	cams map[discord.UserID]*cameraView
	// mediaBytes is the file size of the attachments drawn, by URL, which
	// the fullscreen viewer tells.
	mediaBytes map[string]uint64
	// stickers are the servers' stickers, for the picker.
	stickers guildStickers
	// guildCounts are the members online and in all of each server.
	guildCounts map[discord.GuildID]*guildCount
	// invites are the invite cards shown under messages, by code.
	invites map[string]*inviteCard
	// friends is the friends page and the message requests of the direct
	// messages.
	friends friendsState
	// guild is the boost goal and events of the selected server.
	guild guildInfo
	// gmenu is the menu of the server's name, and newChannel the form that
	// makes a channel from it.
	gmenu      guildMenu
	newChannel createChannel
	// threads are the threads joined and the list of a channel's; newThread
	// is the form that starts one.
	threads   threadState
	newThread createThread
	// forum is the list of posts of the forum open.
	forum forumState
	// search finds messages of the server or conversation open.
	search searchView
	// inbox is the latest messages that mention or answer the user.
	inbox inboxView
	// gset is the settings of a server, open over everything, and cset a
	// channel's; chmenu is a channel's menu.
	gset   guildSettings
	cset   channelSettings
	chmenu channelMenu
	// streamVolumes and streamMuted are how loud each streamer's stream
	// plays, kept for when it is watched again.
	streamVolumes map[discord.UserID]float32
	streamMuted   map[discord.UserID]bool
	// previews are the pictures of streams, by their key, and live the
	// stream whose card shows while its streamer is hovered.
	previews map[string]*streamPreview
	live     liveHover
	// forumPanel is the forum a post open beside it belongs to.
	forumPanel discord.Channel
	// threadMembers are who is in each thread opened.
	threadMembers threadMembers
	// hiddenMsgs are others' messages deleted for this screen only.
	hiddenMsgs map[discord.MessageID]bool
	// textView is the text file open to read, if any.
	textView *textViewer
	// cmdIndexes are the slash commands of each server and conversation.
	cmdIndexes map[string]*cmdIndex
	// previewPx is how wide stream previews are shown, to load them ahead
	// at that size.
	previewPx int
	// viewers are who watch each stream, by its key, as Discord said.
	viewers map[string][]discord.UserID
	// clips is the window that makes clips of the voice channel.
	clips clipView
	// shownBlocked are the messages of blocked users the user asked to see.
	shownBlocked map[discord.MessageID]bool
	// localEdits are what the user changed others' messages to say, only
	// on their screen.
	localEdits map[discord.MessageID]string
	// edits are what messages said before they were edited, and showEdits
	// those whose earlier words show.
	edits map[discord.MessageID][]editVersion
	// translations are the messages shown in the user's language.
	translations map[discord.MessageID]*translation
	// following is who the user follows from voice channel to voice
	// channel, lastVoice the voice channel they were last in, and stats how
	// long they spent in voice.
	following discord.UserID
	lastVoice discord.VoiceState
	// followGuild is the server of the one followed, followTried and
	// followAt the channel last tried to follow them into and when, and
	// followWatched whether their place is looked at.
	followGuild   discord.GuildID
	followTried   discord.ChannelID
	followAt      time.Time
	followWatched bool
	stats         *voiceStats
	// sched is the window to schedule messages, and those waiting.
	sched scheduleView
	// lostVoice is the bar of a voice channel left as Linkcord closed
	// unexpectedly.
	lostVoice lostVoiceView
	// sbPlaying is until when the sound each played on the soundboard
	// sounds, for the blue ring around their picture.
	sbPlaying map[discord.UserID]time.Time
	// tzClicks open the choice of where someone lives, in their profile.
	tzClicks map[discord.UserID]*widget.Clickable
	// reactors are who reacted, by message and emoji, asked for one at a
	// time through reactorJobs.
	reactors    map[reactorsKey]*reactorsEntry
	reactorJobs chan reactorsJob
	showEdits   map[discord.MessageID]bool
	// games are the games of Discord's list running, the newest first.
	games []playing
	// customGames are the programs the user added as games, for the
	// detection's goroutine.
	customGames atomic.Pointer[gameList]
	// gamesOff is that games are not detected nor registered, for the
	// detection's goroutine.
	gamesOff atomic.Bool
	// admins are each server's admin roles, for the crowns beside names.
	admins       map[discord.GuildID]adminRoles
	gamesWatched bool
	// myStatus is the status the user chose here, kept over what the
	// sessions say.
	myStatus discord.Status
	// unreadFrom is the last message read when the channel was opened; the
	// messages after it are marked new.
	unreadFrom discord.MessageID
	// sci sends the account-health analytics events; nil in demo.
	sci *science
	// echoes are the messages shown while being sent, by nonce.
	echoes map[string]discord.MessageID
	// heldUnread is the channel marked unread by hand, not marked read
	// again while it stays open.
	heldUnread discord.ChannelID
	// idle is set while the user is away from the computer, since idleSince.
	idle      bool
	idleSince time.Time
	// chDrag is what is dragged in the channel list, whose rows were last
	// drawn rowHeights tall.
	chDrag     channelDrag
	rowHeights map[int]int

	// detached is set while older messages show in place of the newest,
	// after a jump; flashID is lit until flashUntil.
	detached    bool
	jumpPresent widget.Clickable
	flashID     discord.MessageID
	flashUntil  time.Time
	// downloads are the files saved to the Downloads folder, by address.
	downloads map[string]*download
	// voice is the voice message playing, and voiceCtl the widgets of each.
	voice    *voicePlayer
	voiceCtl map[string]*voiceControls
	// audioPreviews are the bars and lengths of audio files sent, by URL.
	audioPreviews map[string]*audioPreview
	// deleted keeps deleted messages, shown in their place with a sign.
	deleted *deletedLog
	// The video volume chosen last, kept for the next video.
	lastVolume float32
	volumeSet  bool
	u          *ui
	st         *ningen.State

	events     chan gateway.Event
	done       chan struct{}
	stopEvents func()
	closed     bool

	me discord.User

	clicks map[discord.Snowflake]*widget.Clickable

	guildOrder []discord.GuildID
	// tagCard is the card of a server tag clicked, tagClicks the tags.
	tagCard *tagCard
	// expr is the card of an emoji or a sticker clicked in a message.
	expr *exprCard
	// voiceLog is who joined and left the voice channel the user is in.
	voiceLog voiceLog
	// mediaDrags follow the pictures of the chat being dragged out.
	mediaDrags map[string]*mediaDrag
	// activityBtns are the buttons of the activities shown on profiles.
	activityBtns map[activityButtonKey]*widget.Clickable
	// imgEdit is the editor of a picture to send, while open.
	imgEdit *imageEditor
	// incoming is the call ringing the user, nil when none does.
	incoming *incomingCall
	// dmCalls are who is in the call of each direct message and group, and
	// joinCallBtn and joinVideoBtn join the one open.
	dmCalls                   map[discord.ChannelID][]discord.UserID
	joinCallBtn, joinVideoBtn widget.Clickable
	tagClicks                 map[discord.GuildID]*widget.Clickable
	// folders are the server column's folders, openFolders those open, and
	// drag a server or folder being moved.
	folders      []serverFolder
	openFolders  map[int64]bool
	folderClicks map[int64]*widget.Clickable
	drag         guildDrag
	dragHead     int
	homeClick    widget.Clickable
	// selGuild is the server shown, or NullGuildID for direct messages.
	selGuild    discord.GuildID
	lastChannel map[discord.GuildID]discord.ChannelID
	// placeMu keeps the writes of lastplace.json in order.
	placeMu   sync.Mutex
	collapsed map[discord.ChannelID]bool

	rows       []channelRow
	selChannel *discord.Channel

	messages              []discord.Message
	loading, loadingOlder bool
	noOlder               bool
	loadErr, sendErr      string
	historyEpoch          uint64
	refreshing            bool
	refreshPending        bool
	refreshFailures       int
	refreshCancel         context.CancelFunc
	lastRefresh           time.Time
	refreshLive           map[discord.MessageID]*discord.Message
	selectables           map[discord.MessageID]*widget.Selectable
	// richStates hold the clickable spans of each message, and revealed the
	// messages whose spoilers were clicked.
	richStates map[discord.MessageID]*richtextState
	// textStates hold the clickable spans of the other texts of messages,
	// such as embeds and the texts of components, by message and part.
	textStates map[string]*richtextState
	// inter is the state of the buttons, menus and forms of bots.
	inter      interactions
	revealed   map[discord.MessageID]bool
	linkClicks map[string]*widget.Clickable

	guildList, channelList, messageList widget.List
	panes                               paneSettings
	panesLoaded                         bool
	channelResize, memberResize         paneResize
	// cols are where the columns were laid out, as the bars were placed;
	// pictureShown is whether the background picture is behind them, and
	// guildWheel takes the wheel over the server strip.
	cols         paneRects
	pictureShown bool
	guildWheel   bool
	// panelReserve is the height kept free under the servers and the
	// channels for the user panel floating over them, or 0; panelFloats is
	// whether it floats, set before it is laid out.
	panelReserve int
	panelFloats  bool
	// guildStripHover is whether the pointer is over the server strip,
	// where its scroll bar shows.
	guildStripHover bool
	// guildStripFocus is whether the last press was on the server strip,
	// which keeps its scroll bar shown, as Discord's shows while a server
	// in it has the focus.
	guildStripFocus bool
	// guildHover notes the pointer over the strip down the side.
	guildHover bool

	composer    widget.Editor
	typingUntil time.Time
	typers      map[discord.UserID]time.Time

	// comp is the box to write, and focusComposer asks to give it the
	// keyboard focus on the next frame.
	comp          composerState
	// launcher is the App Launcher of the box's apps button.
	launcher appLauncher
	focusComposer bool

	// viewer shows a picture over everything, if open.
	viewer *imageViewer
	video  *videoViewer

	// The profile card, if open, and the profiles already loaded.
	profile   *profileView
	profiles  map[profileKey]*profileData
	// pedit is the Profiles page's avatar, banner, colors and name style.
	pedit profileEdit
	selfClick widget.Clickable
	gameBar   gameBar
	// userClicks open the profile of the member clicked in the member list,
	// and msgClicks of the author clicked in the messages.
	userClicks map[discord.UserID]*widget.Clickable
	msgClicks  map[msgClickKey]*widget.Clickable
	titleClick widget.Clickable

	// The member list at the right of the messages.
	showMembers   bool
	membersToggle widget.Clickable
	// The buttons of the header in a thread: joining it, and its menu.
	joinThreadBtn, threadMoreBtn widget.Clickable
	// threadsBtn and bellBtn are a channel's Threads and notifications.
	threadsBtn, bellBtn widget.Clickable
	// nav goes back and forward through the channels opened.
	nav navHistory
	// searchOverSide puts the search box over the members, as Discord's
	// header goes across them.
	searchOverSide bool
	// callBtn and videoCallBtn call the direct message or group open.
	callBtn, videoCallBtn widget.Clickable
	// firstBtn goes to the first message of the channel; loadingNewer is
	// set while the messages after those shown load, past a jump.
	firstBtn     widget.Clickable
	// pins is the list of the open channel's pinned messages.
	pins pinsView
	loadingNewer bool
	memberRows   []memberRow
	memberList   widget.List
	memberChunk  int
	// demo reports whether the chat shows made-up data, and must not
	// contact Discord.
	demo bool

	// presencePending reports whether a redraw for presence updates is
	// already queued, so that busy servers do not flood the window.
	presencePending atomic.Bool
	// openChannel is the ID of the channel open, for the gateway's
	// goroutine to tell what is in view.
	openChannel atomic.Uint64
	// openGuild is the ID of the server open, likewise.
	openGuild atomic.Uint64
	// followOn is c.following.IsValid(), for watchFollow's goroutine.
	followOn atomic.Bool
	// viewerOnly is set while only a viewer and what opens over it are
	// drawn.
	viewerOnly bool
	// guildBadges are the unread marks of servers, worked out lately; rels
	// the relationships, read at relsAt.
	guildBadges map[discord.GuildID]guildBadge
	// inviteChs are the channels to invite people to of servers, worked out
	// lately (see inviteChannel); chIDBuf is reused for the IDs of a
	// server's channels; banner is the banner URL of the server shown.
	inviteChs map[discord.GuildID]cachedInvite
	chIDBuf []discord.ChannelID
	banner  cachedBanner
	// dmUnread are the conversations with unread messages, worked out
	// lately.
	dmUnread cachedDMs
	perms    map[discord.ChannelID]cachedPerm
	// ackTimers are the channels seen waiting to be marked read.
	ackTimers map[discord.ChannelID]*time.Timer
	rels      []discord.Relationship
	relsAt    time.Time

	// act is what can be done to messages: see actions.go.
	act actionState
	// fwd is the form that asks where to forward messages, and msel the
	// messages selected to do something with all of them.
	fwd  forwardForm
	msel multiSelect

	// call is the voice channel open in the middle, and sounds the sounds of
	// the soundboard.
	call   callView
	sounds soundboard
	// menu is the menu open at the pointer, if any, and umenu that of a user.
	menu  menuState
	umenu userMenu
	// pointerAt is where the pointer is in the window, where menus open.
	pointerAt image.Point
	// feed is Discord's recent activity, the member list's Activity
	// section, and feedClicks the clicks of its header and cards.
	feed       memberFeed
	feedClicks map[string]*widget.Clickable
	// feedPop is the popout of the Activity cards, feedAbout the modal
	// About Recent Activity.
	feedPop   feedPopout
	feedAbout feedAbout
	// rightTags watch right clicks on what has a menu, by name.
	rightTags map[string]*int
	// voiceClicks open the profiles of the people in voice channels.
	voiceClicks map[discord.UserID]*widget.Clickable
	// unreadDMClicks open the unread conversations above the servers.
	unreadDMClicks map[discord.ChannelID]*widget.Clickable
	// copyText is copied to the clipboard on the next frame.
	copyText string
	// exportBuf keeps every message shown in a channel this session, never
	// trimmed, for Export Chat.
	exportBuf map[discord.ChannelID]map[discord.MessageID]discord.Message
	// demoNotes are the notes written in the demo.
	demoNotes map[discord.UserID]string
	// sel is the text selected in the messages.
	sel textSelection
	// settings is the screen of the user's settings, while open.
	settings settingsView
	// callers are who is in the voice channel callersOf, the user's, to hear
	// who joins and leaves it.
	callers   map[discord.UserID]bool
	callersOf discord.ChannelID
	// liveCallers are who of them stream.
	liveCallers map[discord.UserID]bool
	// voiceStatuses are what the voice channels say they are about, under
	// their names; voiceChatBtns open their text chat, and voiceGearBtns
	// their menu.
	voiceStatuses map[discord.ChannelID]string
	// voiceStarts are when people came into each voice channel.
	voiceStarts   map[discord.ChannelID]time.Time
	voiceChatBtns map[discord.ChannelID]*widget.Clickable
	voiceGearBtns map[discord.ChannelID]*widget.Clickable
	// rpcActivities are what programs connected to the RPC show the user
	// doing, by connection.
	rpcActivities map[string]rpcActivity
	// pollClicks are the clicks of the answers and buttons of polls, and
	// pollChoice the answers chosen of those that take several, until
	// voted.
	pollClicks map[string]*widget.Clickable
	pollChoice map[discord.MessageID]map[int]bool
	// pressTag is what was last pressed, at pressAt, for double clicks.
	pressTag event.Tag
	pressAt  time.Duration
}

// msgClickKey is the avatar (part 0) or the name (part 1) of a message.
type msgClickKey struct {
	id   discord.MessageID
	part int
}

func (c *chatView) userClick(id discord.UserID) *widget.Clickable {
	cl, ok := c.userClicks[id]
	if !ok {
		cl = new(widget.Clickable)
		c.userClicks[id] = cl
	}
	return cl
}

func (c *chatView) msgClick(id discord.MessageID, part int) *widget.Clickable {
	k := msgClickKey{id, part}
	cl, ok := c.msgClicks[k]
	if !ok {
		cl = new(widget.Clickable)
		c.msgClicks[k] = cl
	}
	return cl
}

func newChatView(u *ui, st *ningen.State) *chatView {
	c := &chatView{
		u:              u,
		st:             st,
		events:         make(chan gateway.Event, 64),
		done:           make(chan struct{}),
		clicks:         make(map[discord.Snowflake]*widget.Clickable),
		lastChannel:    make(map[discord.GuildID]discord.ChannelID),
		collapsed:      make(map[discord.ChannelID]bool),
		selectables:    make(map[discord.MessageID]*widget.Selectable),
		linkClicks:     make(map[string]*widget.Clickable),
		typers:         make(map[discord.UserID]time.Time),
		profiles:       make(map[profileKey]*profileData),
		userClicks:     make(map[discord.UserID]*widget.Clickable),
		msgClicks:      make(map[msgClickKey]*widget.Clickable),
		rightTags:      make(map[string]*int),
		voiceClicks:    make(map[discord.UserID]*widget.Clickable),
		unreadDMClicks: make(map[discord.ChannelID]*widget.Clickable),
		demoNotes:      make(map[discord.UserID]string),
		richStates:     make(map[discord.MessageID]*richtextState),
		textStates:     make(map[string]*richtextState),
		revealed:       make(map[discord.MessageID]bool),
		showMembers:    true,
		act:            newActionState(),
	}
	// The demo, and the tests that draw it, keep nothing on disk: the log of
	// the user's own deleted messages is not theirs to read or write.
	if os.Getenv(demoEnvVar) != "" || u.demoing {
		c.deleted = newDeletedLog("")
	} else {
		c.deleted = newDeletedLog(deletedLogPath())
		c.deleted.setOff(u.app.HideDeleted)
	}
	// Deleted messages are copied before the state forgets them.
	st.PreHandler = handler.New()
	st.PreHandler.AddSyncHandler(func(ev *gateway.MessageDeleteEvent) {
		if m, err := st.Cabinet.Message(ev.ChannelID, ev.ID); err == nil {
			c.deleted.record(*m)
		}
	})
	st.PreHandler.AddSyncHandler(func(ev *gateway.MessageDeleteBulkEvent) {
		for _, id := range ev.IDs {
			if m, err := st.Cabinet.Message(ev.ChannelID, id); err == nil {
				c.deleted.record(*m)
			}
		}
	})
	c.friends.init()
	c.guild.init()
	c.inter.init()
	c.memberList.Axis = layout.Vertical
	c.guildList.Axis = layout.Vertical
	c.channelList.Axis = layout.Vertical
	c.messageList.Axis = layout.Vertical
	c.messageList.ScrollToEnd = true
	c.composer.Submit = true

	stopChan, stopStatus, stopPolls, stopMine := st.AddChanHandler(c.events), c.watchVoiceStatus(), c.watchPolls(), c.watchMyPresence()
	stopSounds, stopViewers := c.watchSoundboard(), c.watchViewers()
	stopCalls, stopIdle, stopBeat := c.watchCalls(), c.watchIdle(), c.watchHeartbeat()
	c.stopEvents = func() {
		stopBeat()
		stopIdle()
		stopCalls()
		stopChan()
		stopStatus()
		stopPolls()
		stopMine()
		stopSounds()
		stopViewers()
	}
	go c.pump()
	return c
}

// pump forwards the gateway events the interface shows to the window's
// goroutine.
func (c *chatView) pump() {
	for {
		select {
		case <-c.done:
			return
		case ev := <-c.events:
			switch ev := ev.(type) {
			case *gateway.ReadyEvent:
				c.u.post(func() {
					// Discord may give the session a new token as it
					// connects, which the old one stops working for: kept,
					// or the next start is signed out.
					if ev.AuthToken != "" && ev.AuthToken != c.u.token {
						c.u.tokenRefreshed(c.st, ev.AuthToken)
					}
					c.u.onReady(c.st, ev)
				})
			case *gateway.ResumedEvent:
				c.u.post(func() {
					if !c.closed && c.u.chat == c {
						c.trackResumed()
						c.refreshCurrentChat()
					}
				})
			case *authTokenRefreshEvent:
				c.u.post(func() { c.u.tokenRefreshed(c.st, ev.Token) })
			case *gateway.GuildMemberListUpdateEvent:
				// Only the list of the server open is shown: the others'
				// changes need no frame.
				if uint64(ev.GuildID) != c.openGuild.Load() {
					break
				}
				c.u.postSoon(func() {
					if ch := c.selChannel; ch != nil && ch.GuildID == ev.GuildID && c.st.MemberState.ListID(ch) == ev.ID {
						c.rebuildMembers()
					}
				})
			case *gateway.PresenceUpdateEvent:
				// Presences are read while laying out; one redraw at a time
				// is enough for any number of updates. Those of a server not
				// open show nowhere until it is (friends and conversations
				// come without a server, and do redraw).
				if ev.GuildID.IsValid() && uint64(ev.GuildID) != c.openGuild.Load() {
					break
				}
				if c.presencePending.CompareAndSwap(false, true) {
					c.u.postSoon(func() {
						c.presencePending.Store(false)
						if ch := c.selChannel; ch != nil && ch.Type == discord.GroupDM {
							c.rebuildMembers()
						}
					})
				}
			case *interactionSuccessEvent:
				c.u.post(func() { c.interactionDone(ev.Nonce, true) })
			case *interactionFailureEvent:
				c.u.post(func() { c.interactionDone(ev.Nonce, false) })
			case *modalCreateEvent:
				c.u.post(func() {
					// The form answers a click of this client, which stays
					// pending until the form shows.
					delete(c.inter.pending, ev.Nonce)
					c.openModal(*ev)
				})
			case *gateway.UserUpdateEvent:
				// The user's own, as when they get or lose Nitro.
				c.u.post(func() {
					if ev.ID == c.me.ID {
						c.me = ev.User
					}
				})
			case *gateway.RelationshipAddEvent, *gateway.RelationshipRemoveEvent:
				// The gateway state keeps the friends; the lists read it
				// while laying out.
				c.u.win.Invalidate()
			case *gateway.MessageCreateEvent, *gateway.MessageUpdateEvent, *gateway.MessageDeleteEvent, *gateway.MessageDeleteBulkEvent,
				*gateway.TypingStartEvent, *read.UpdateEvent,
				*gateway.GuildCreateEvent, *gateway.GuildDeleteEvent, *gateway.GuildUpdateEvent,
				*gateway.ChannelCreateEvent, *gateway.ChannelUpdateEvent, *gateway.ChannelDeleteEvent,
				*gateway.VoiceStateUpdateEvent, *gateway.GuildMembersChunkEvent,
				*gateway.MessageReactionAddEvent, *gateway.MessageReactionRemoveEvent,
				*gateway.MessageReactionRemoveAllEvent, *gateway.MessageReactionRemoveEmojiEvent,
				*gateway.ThreadCreateEvent, *gateway.ThreadUpdateEvent, *gateway.ThreadDeleteEvent, *gateway.ThreadListSyncEvent,
				*gateway.ThreadMemberUpdateEvent, *gateway.ThreadMembersUpdateEvent:
				// What happens in a channel not open changes no more than
				// its unread mark: it waits for a frame a little later.
				if ch, ok := eventChannel(ev); ok && uint64(ch) != c.openChannel.Load() {
					c.u.postSoon(func() { c.apply(ev) })
				} else {
					c.u.post(func() { c.apply(ev) })
				}
			}
		}
	}
}

// eventGuild is the server an event that changes unread marks happened in.
func eventGuild(ev gateway.Event) (discord.GuildID, bool) {
	var g discord.GuildID
	switch ev := ev.(type) {
	case *gateway.MessageCreateEvent:
		g = ev.GuildID
	case *gateway.MessageUpdateEvent:
		g = ev.GuildID
	case *gateway.MessageDeleteEvent:
		g = ev.GuildID
	case *read.UpdateEvent:
		g = ev.GuildID
	case *gateway.ChannelCreateEvent:
		g = ev.GuildID
	case *gateway.ChannelUpdateEvent:
		g = ev.GuildID
	case *gateway.ChannelDeleteEvent:
		g = ev.GuildID
	case *gateway.GuildCreateEvent:
		g = ev.ID
	case *gateway.GuildUpdateEvent:
		g = ev.ID
	case *gateway.ThreadCreateEvent:
		g = ev.GuildID
	case *gateway.ThreadUpdateEvent:
		g = ev.GuildID
	case *gateway.ThreadDeleteEvent:
		g = ev.GuildID
	case *gateway.ThreadListSyncEvent:
		g = ev.GuildID
	case *gateway.ThreadMembersUpdateEvent:
		g = ev.GuildID
	}
	return g, g.IsValid()
}

// unreadEvent reports whether ev can change what is unread: what eventGuild
// gives the server of.
func unreadEvent(ev gateway.Event) bool {
	switch ev.(type) {
	case *gateway.MessageCreateEvent, *gateway.MessageUpdateEvent, *gateway.MessageDeleteEvent, *read.UpdateEvent,
		*gateway.ChannelCreateEvent, *gateway.ChannelUpdateEvent, *gateway.ChannelDeleteEvent:
		return true
	}
	return false
}

// eventChannel is the channel a message, typing or reaction event is of.
func eventChannel(ev gateway.Event) (discord.ChannelID, bool) {
	switch ev := ev.(type) {
	case *gateway.MessageCreateEvent:
		return ev.ChannelID, true
	case *gateway.MessageUpdateEvent:
		return ev.ChannelID, true
	case *gateway.MessageDeleteEvent:
		return ev.ChannelID, true
	case *gateway.MessageDeleteBulkEvent:
		return ev.ChannelID, true
	case *gateway.TypingStartEvent:
		return ev.ChannelID, true
	case *gateway.MessageReactionAddEvent:
		return ev.ChannelID, true
	case *gateway.MessageReactionRemoveEvent:
		return ev.ChannelID, true
	case *gateway.MessageReactionRemoveAllEvent:
		return ev.ChannelID, true
	case *gateway.MessageReactionRemoveEmojiEvent:
		return ev.ChannelID, true
	}
	return 0, false
}

func (c *chatView) close() {
	if c.closed {
		return
	}
	c.closed = true
	if c.refreshCancel != nil {
		c.refreshCancel()
	}
	c.closeVideo()
	c.stopWatching()
	c.stopVoice()
	c.closeSettings()
	// A call does not outlive the session it belongs to.
	c.u.leaveVoice()
	c.u.voice.demoChannel = 0
	c.stopEvents()
	c.stopAcks()
	if c.sci != nil {
		c.sci.stop()
	}
	close(c.done)
	stopNarrator()
	if c.stats != nil {
		c.stats.save()
	}
	// A change to the deleted messages still waiting is written now.
	c.deleted.flush()
	st := c.st
	go func() {
		if err := st.Close(); err != nil {
			slog.Error("failed to close session", "err", err)
		}
	}()
}

// load fills the chat from the ready event.
func (c *chatView) load(ready *gateway.ReadyEvent) {
	c.me = ready.User
	c.inter.sessionID = ready.SessionID
	if !c.demo {
		if c.sci == nil {
			c.sci = newScience(c.st.Client.Client, nil)
		}
		c.sci.setSession(ready.AnalyticsToken, ready.User.ID)
		c.loadExperiments()
		c.sendTimeSpentSession()
		c.sci.track("app_opened", map[string]any{}, "app_opened", 5*time.Minute)
		nch := 0
		for _, g := range ready.Guilds {
			nch += len(g.Channels)
		}
		c.trackReady(len(ready.Guilds), nch)
	}
	// Games and programs show what the user does in them through the RPC,
	// as Discord's app has them.
	if !c.demo {
		me := ready.User
		c.u.rpcMe.Store(&me)
		c.u.startRPC()
		if !c.gamesWatched {
			c.gamesWatched = true
			c.applyCustomGames()
			c.gamesOff.Store(c.u.app.NoGameDetection)
			c.watchGames()
			c.watchGameHeartbeats()
			c.watchVoiceStats()
			c.watchScheduled()
			if !c.resumeAfterUpdate() {
				c.checkLostVoice()
			}
		}
	}
	c.startCommunity()

	seen := make(map[discord.GuildID]bool)
	var order []discord.GuildID
	// The settings can still name servers left on another device: only those
	// in the ready event are kept.
	here := make(map[discord.GuildID]bool, len(ready.Guilds))
	// The threads the user joined come with their servers.
	c.threads.joined = nil
	for _, g := range ready.Guilds {
		here[g.ID] = true
		c.threads.noteGuild(g)
	}
	// The settings can be missing, in which case the servers keep the order
	// of the ready event.
	if settings := ready.UserSettings; settings != nil {
		for _, folder := range settings.GuildFolders {
			for _, id := range folder.GuildIDs {
				if !seen[id] && here[id] {
					seen[id] = true
					order = append(order, id)
				}
			}
		}
		for _, id := range settings.GuildPositions {
			if !seen[id] && here[id] {
				seen[id] = true
				order = append(order, id)
			}
		}
	}
	// Servers missing from the settings were joined last and go first, as
	// in Discord.
	var missing []discord.GuildID
	for _, g := range ready.Guilds {
		if !seen[g.ID] {
			missing = append(missing, g.ID)
		}
	}
	c.guildOrder = append(missing, order...)
	c.folders = nil
	if settings := ready.UserSettings; settings != nil {
		for _, f := range settings.GuildFolders {
			c.folders = append(c.folders, serverFolder{ID: int64(f.ID), Name: f.Name, Color: uint32(f.Color), Guilds: f.GuildIDs})
		}
	}
	c.syncFolders()
	if c.selChannel != nil {
		// A fresh READY after reconnect must keep the conversation open.
		c.rebuildRows()
		c.rebuildMembers()
		c.requestMembers(0)
		c.refreshCurrentChat()
	} else {
		// Linkcord opens where it was left: the server, and its channel.
		start := c.loadLastPlace()
		if !slices.Contains(c.guildOrder, start) {
			start = discord.NullGuildID
		}
		c.selectGuild(start)
		// The message requests are known only from the list of direct
		// messages, which the gateway does not send with them marked.
		c.loadMessageRequests()
	}
}

func (c *chatView) click(id discord.Snowflake) *widget.Clickable {
	cl, ok := c.clicks[id]
	if !ok {
		cl = new(widget.Clickable)
		c.clicks[id] = cl
	}
	return cl
}

func (c *chatView) selectGuild(id discord.GuildID) {
	c.selGuild = id
	c.notePage()
	c.saveLastPlace()
	c.channelList.Position = layout.Position{}
	if id.IsValid() && !c.demo {
		go c.st.MemberState.Subscribe(id)
	}
	c.guild.popup = popupNone
	c.loadEvents(id)
	c.requestVoiceStatus(id)
	c.rebuildRows()
	if chID, ok := c.lastChannel[id]; ok {
		for _, r := range c.rows {
			if r.ch.ID == chID && r.kind != rowVoiceMember {
				c.selectChannel(r.ch)
				return
			}
		}
	}
	// Open the first text channel of a server, as Discord does.
	if id.IsValid() {
		for _, r := range c.rows {
			if r.kind == rowText {
				c.selectChannel(r.ch)
				return
			}
		}
	}
	// The direct messages open on the friends, as in Discord.
	if !id.IsValid() {
		c.openHome(homeFriends)
		return
	}
	c.closeChannel()
	c.setTitle(appName)
}

// closeChannel leaves the open channel, if any, so that nothing is shown in
// the middle until something else is opened.
func (c *chatView) closeChannel() {
	if c.refreshCancel != nil {
		c.refreshCancel()
		c.refreshCancel = nil
	}
	// Loads on their way for the channel are dropped when they arrive.
	c.historyEpoch++
	// A call in its own window goes on while another chat is shown here.
	if !c.u.popped() {
		c.closeCall()
	}
	c.friends.page = homeNone
	c.selChannel, c.messages = nil, nil
	c.notePage()
	c.comp.files, c.comp.mentions, c.comp.mentionOn, c.comp.emoji = nil, nil, false, nil
	c.act.reset()
	c.leaveSelection()
	c.memberRows, c.memberChunk = nil, 0
}

func isVoice(t discord.ChannelType) bool {
	return t == discord.GuildVoice || t == discord.GuildStageVoice
}

func isTextual(t discord.ChannelType) bool {
	switch t {
	case discord.GuildText, discord.GuildAnnouncement, discord.DirectMessage, discord.GroupDM,
		discord.GuildPublicThread, discord.GuildPrivateThread, discord.GuildAnnouncementThread:
		return true
	}
	return false
}

// rebuildRows recomputes the lines of the channel column.
func (c *chatView) rebuildRows() {
	c.rows = c.rows[:0]
	if !c.selGuild.IsValid() {
		c.rows = append(c.rows, channelRow{kind: rowHome, ch: discord.Channel{ID: friendsRowID}, label: "Friends"})
		if len(c.friends.requests) > 0 {
			c.rows = append(c.rows, channelRow{kind: rowHome, ch: discord.Channel{ID: requestsRowID}, label: "Message Requests"})
		}
		channels, err := c.privateChannels(), error(nil)
		if err != nil {
			slog.Error("failed to get private channels", "err", err)
		}
		slices.SortFunc(channels, func(a, b discord.Channel) int {
			return cmp.Compare(lastActivity(b), lastActivity(a))
		})
		for _, ch := range channels {
			// Message requests wait in their own page until accepted.
			if c.friends.requestIDs[ch.ID] {
				continue
			}
			c.rows = append(c.rows, channelRow{kind: rowDM, ch: ch, label: c.dmName(ch)})
		}
		return
	}

	c.rows = append(c.rows, c.guildInfoRows()...)
	channels, err := c.st.Cabinet.Channels(c.selGuild)
	if err != nil {
		slog.Error("failed to get channels", "err", err, "guild_id", c.selGuild)
		return
	}
	hideMuted := c.u.app.hidesMuted(c.selGuild)
	// Only the channels followed, where the user chose so in Channels &
	// Roles, and the one open.
	optIn := c.optInOn(c.selGuild)
	follows := c.followed(c.selGuild)
	var open discord.ChannelID
	if c.selChannel != nil {
		open = c.selChannel.ID
	}
	var top, categories, pinned []discord.Channel
	children := make(map[discord.ChannelID][]discord.Channel)
	for _, ch := range channels {
		switch {
		case ch.Type == discord.GuildCategory:
			categories = append(categories, ch)
		case !isTextual(ch.Type) && !isVoice(ch.Type) && !isForum(ch.Type):
			// Other kinds are not supported yet.
		case isThread(ch.Type):
			// Listed under their channel.
		case !c.can(ch.ID, discord.PermissionViewChannel) && !c.u.app.ShowHiddenChannels:
		case optIn && !isFollowed(follows, ch) && ch.ID != open:
		case hideMuted && c.st.ChannelIsMuted(ch.ID, ningen.UnreadOpts{}):
		case slices.Contains(c.u.app.PinnedChannels, ch.ID):
			pinned = append(pinned, ch)
		case ch.ParentID.IsValid():
			children[ch.ParentID] = append(children[ch.ParentID], ch)
		default:
			top = append(top, ch)
		}
	}
	// Text channels go before voice channels, then by position.
	sortChannels := func(chs []discord.Channel) {
		slices.SortFunc(chs, func(a, b discord.Channel) int {
			va, vb := isVoice(a.Type), isVoice(b.Type)
			if va != vb {
				if va {
					return 1
				}
				return -1
			}
			return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID))
		})
	}
	slices.SortFunc(categories, func(a, b discord.Channel) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID))
	})

	voiceStates, _ := c.st.Cabinet.VoiceStates(c.selGuild)
	add := func(ch discord.Channel) {
		if isVoice(ch.Type) {
			c.rows = append(c.rows, channelRow{kind: rowVoice, ch: ch, label: ch.Name})
			var members []channelRow
			for _, vs := range voiceStates {
				if vs.ChannelID == ch.ID {
					members = append(members, channelRow{
						kind:   rowVoiceMember,
						ch:     ch,
						user:   vs.UserID,
						label:  c.memberName(c.selGuild, vs.UserID, vs.Member),
						vs:     vs,
						avatar: c.voiceAvatarURL(c.selGuild, vs),
						live:   vs.SelfStream,
					})
				}
			}
			// By name, so that people keep their place instead of moving
			// whenever their voice state changes.
			slices.SortFunc(members, func(a, b channelRow) int {
				return cmp.Or(
					strings.Compare(strings.ToLower(a.label), strings.ToLower(b.label)),
					cmp.Compare(a.user, b.user),
				)
			})
			c.rows = append(c.rows, members...)
			return
		}
		c.rows = append(c.rows, channelRow{kind: rowText, ch: ch, label: ch.Name})
		c.rows = append(c.rows, c.threadRows(channels, ch)...)
	}

	// Pinned channels first, out of their categories.
	sortChannels(pinned)
	for _, ch := range pinned {
		add(ch)
	}
	sortChannels(top)
	for _, ch := range top {
		add(ch)
	}
	for _, cat := range categories {
		chs := children[cat.ID]
		if len(chs) == 0 {
			continue
		}
		c.rows = append(c.rows, channelRow{kind: rowCategory, ch: cat, label: cat.Name})
		if c.collapsed[cat.ID] {
			continue
		}
		sortChannels(chs)
		for _, ch := range chs {
			add(ch)
		}
	}
}

func lastActivity(ch discord.Channel) discord.Snowflake {
	if ch.LastMessageID.IsValid() {
		return discord.Snowflake(ch.LastMessageID)
	}
	return discord.Snowflake(ch.ID)
}

// dmName is how a direct message is called: its name, or its recipients.
func (c *chatView) dmName(ch discord.Channel) string {
	if ch.Name != "" {
		return ch.Name
	}
	names := make([]string, 0, len(ch.DMRecipients))
	for _, r := range ch.DMRecipients {
		name := r.DisplayOrUsername()
		if rel, ok := c.st.RelationshipState.FullRelationship(r.ID); ok && rel.Nickname != nil && *rel.Nickname != "" {
			name = *rel.Nickname
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return "Direct message"
	}
	return strings.Join(names, ", ")
}

// voiceAvatarURL is the picture of the user of vs: their server avatar, if
// any, or their own. It is "" when the user isn't known yet, which shows
// their initials instead.
func (c *chatView) voiceAvatarURL(guildID discord.GuildID, vs discord.VoiceState) string {
	if vs.Member != nil {
		if vs.Member.Avatar != "" {
			return cdnSize(vs.Member.AvatarURLWithType(discord.PNGImage, guildID))
		}
		if vs.Member.User.ID.IsValid() {
			return c.authorAvatarURL(guildID, vs.Member.User)
		}
	}
	if m, err := c.st.Cabinet.Member(guildID, vs.UserID); err == nil {
		return c.authorAvatarURL(guildID, m.User)
	}
	if u, err := c.st.Cabinet.User(vs.UserID); err == nil {
		return c.authorAvatarURL(guildID, *u)
	}
	return ""
}

// authorName is the name a message's author shows with: a webhook's the
// one it sent, anyone else's as the server calls them, else as the message
// gives it, as Discord.
func (c *chatView) authorName(guildID discord.GuildID, m discord.Message) string {
	if m.WebhookID.IsValid() && m.Author.Username != "" {
		return m.Author.Username
	}
	if n := c.knownName(guildID, m.Author.ID, nil); n != "" {
		return n
	}
	return cmp.Or(m.Author.DisplayOrUsername(), "User")
}

// memberName is how a user is called in a server: their nickname, display
// name, or username. member may be nil.
func (c *chatView) memberName(guildID discord.GuildID, userID discord.UserID, member *discord.Member) string {
	// The nickname being changed in the Edit Profile window, as it will be.
	if n, ok := c.previewNick(guildID, userID); ok {
		return n
	}
	if n := c.knownName(guildID, userID, member); n != "" {
		return n
	}
	return "User"
}

// knownName is memberName, or nothing when the name is not known.
func (c *chatView) knownName(guildID discord.GuildID, userID discord.UserID, member *discord.Member) string {
	// The member that comes with a mention has no user, and often no
	// nickname: then the member the state knows is asked, and the user.
	if (member == nil || (member.Nick == "" && member.User.DisplayOrUsername() == "")) && guildID.IsValid() {
		if known, err := c.st.Cabinet.Member(guildID, userID); err == nil {
			member = known
		}
	}
	if member != nil {
		if member.Nick != "" {
			return member.Nick
		}
		if n := member.User.DisplayOrUsername(); n != "" {
			return n
		}
	}
	if u, err := c.st.Cabinet.User(userID); err == nil && u.DisplayOrUsername() != "" {
		return u.DisplayOrUsername()
	}
	return ""
}

// mentionName is the name shown for a mention of the user id in m: that of
// the server's member, else of the user as the message gives it. A member not
// known is asked for, so that the name shows when the answer comes.
func (c *chatView) mentionName(guildID discord.GuildID, id discord.UserID, m discord.Message) string {
	var given string
	for _, u := range m.Mentions {
		if u.ID != id {
			continue
		}
		if n := c.knownName(guildID, id, u.Member); n != "" {
			return n
		}
		given = u.User.DisplayOrUsername()
	}
	if given == "" {
		if n := c.knownName(guildID, id, nil); n != "" {
			return n
		}
		if m.Author.ID == id {
			given = m.Author.DisplayOrUsername()
		}
	}
	if guildID.IsValid() && !c.demo && id.IsValid() {
		if c.askedMembers == nil {
			c.askedMembers = make(map[discord.UserID]bool)
		}
		if !c.askedMembers[id] {
			c.askedMembers[id] = true
			go c.st.MemberState.RequestMember(guildID, id)
		}
	}
	if given == "" {
		return "unknown-user"
	}
	return given
}

func (c *chatView) selectChannel(ch discord.Channel) {
	if c.selChannel != nil && c.selChannel.ID == ch.ID {
		return
	}
	c.nav.note(ch.ID)
	// Anything but another post of the forum beside takes the whole chat.
	if !isThread(ch.Type) || ch.ParentID != c.forumPanel.ID {
		c.forumPanel = discord.Channel{}
	}
	if c.refreshCancel != nil {
		c.refreshCancel()
		c.refreshCancel = nil
	}
	c.historyEpoch++
	// A call in its own window goes on while another chat is shown here.
	if !c.u.popped() {
		c.closeCall()
	}
	c.friends.page = homeNone
	c.refreshing, c.refreshPending, c.refreshFailures = false, false, 0
	c.lastRefresh, c.refreshLive = time.Time{}, nil
	// A thread not joined is listed only while open.
	if c.openThreadID().IsValid() || isThread(ch.Type) {
		defer c.rebuildRows()
	}
	c.selChannel = &ch
	c.trackChannelOpened(ch)
	c.notePage()
	c.lastChannel[c.selGuild] = ch.ID
	c.saveLastPlace()
	c.askCall(ch)
	c.messages, c.loadErr, c.sendErr = nil, "", ""
	c.loading, c.loadingOlder, c.noOlder = true, false, false
	c.detached = false
	c.messageList.Position = layout.Position{}
	clear(c.typers)
	// Typing was announced in the channel left; the new one is told anew.
	c.typingUntil = time.Time{}
	// What was read before opening it, for the "new" line above the rest.
	c.unreadFrom, c.heldUnread = 0, 0
	clear(c.echoes)
	if rs := c.st.ReadState.ReadState(ch.ID); rs != nil && ch.LastMessageID > rs.LastMessageID {
		c.unreadFrom = rs.LastMessageID
	}
	clear(c.selectables)
	clear(c.msgClicks)
	clear(c.richStates)
	clear(c.textStates)
	c.inter.open = ""
	clear(c.revealed)
	c.comp.files, c.comp.mentions, c.comp.mentionOn, c.comp.emoji = nil, nil, false, nil
	c.act.reset()
	c.leaveSelection()
	c.memberRows, c.memberChunk = nil, 0
	c.memberList.Position = layout.Position{}
	c.rebuildMembers()
	c.requestMembers(0)

	title := "#" + ch.Name
	if !ch.GuildID.IsValid() {
		title = "@" + c.dmName(ch)
	}
	c.setTitle(title + " - " + appName)

	if c.hiddenChannel(ch) {
		// Its messages cannot be read; what is known of it shows instead.
		c.loading = false
		return
	}
	if isForum(ch.Type) {
		// A forum has posts in place of messages.
		c.loading = false
		c.openForum(ch)
		return
	}
	id, epoch := ch.ID, c.historyEpoch
	demo := c.demo
	go func() {
		// The history comes from Discord, which may hold newer messages than
		// the cache; the demo has no connection and keeps its own.
		var msgs []discord.Message
		var err error
		if demo {
			// A channel the demo wrote nothing in is empty.
			if msgs, err = c.st.Cabinet.Messages(id); errors.Is(err, store.ErrNotFound) {
				err = nil
			}
		} else {
			msgs, err = c.st.Client.Messages(id, 50)
		}
		c.u.post(func() {
			if c.closed || c.historyEpoch != epoch || c.selChannel == nil || c.selChannel.ID != id {
				return
			}
			c.loading = false
			defer c.runPendingRefresh()
			if err != nil {
				c.loadErr = "Could not load messages: " + err.Error()
				return
			}
			c.noOlder = len(msgs) < 50
			c.messages = c.deleted.merge(id, sortedMessages(msgs), historyStart(msgs, !c.noOlder), 0)
			c.keepForExport()
			c.seen(id)
			c.requestAuthors(c.messages)
		})
	}()
}

func sortedMessages(msgs []discord.Message) []discord.Message {
	msgs = slices.Clone(msgs)
	slices.SortFunc(msgs, func(a, b discord.Message) int { return cmp.Compare(a.ID, b.ID) })
	return msgs
}

// loadOlder fetches the messages before the oldest one shown.
func (c *chatView) loadOlder() {
	if c.demo {
		c.noOlder = true
		return
	}
	if c.selChannel == nil || c.loading || c.loadingOlder || c.refreshing || c.noOlder || len(c.messages) == 0 {
		return
	}
	c.loadingOlder = true
	id, before, epoch := c.selChannel.ID, c.messages[0].ID, c.historyEpoch
	go func() {
		msgs, err := c.st.MessagesBefore(id, before, 50)
		c.u.post(func() {
			if c.closed || c.historyEpoch != epoch || c.selChannel == nil || c.selChannel.ID != id {
				return
			}
			c.loadingOlder = false
			defer c.runPendingRefresh()
			if err != nil {
				slog.Error("failed to load older messages", "err", err)
				// Stop trying until the channel is opened again, instead of
				// asking again on every frame.
				c.noOlder = true
				return
			}
			if len(msgs) < 50 {
				c.noOlder = true
			}
			older := c.deleted.merge(id, sortedMessages(msgs), historyStart(msgs, !c.noOlder), before)
			c.messages = append(older, c.messages...)
			c.keepForExport()
			// Keep showing the same messages instead of jumping to the top.
			c.messageList.Position.First += len(older)
			c.requestAuthors(older)
		})
	}()
}

// requestAuthors asks the gateway for the members who wrote msgs, so that
// their nicknames and colors show.
func (c *chatView) requestAuthors(msgs []discord.Message) {
	if c.demo || c.selChannel == nil || !c.selChannel.GuildID.IsValid() {
		return
	}
	guildID := c.selChannel.GuildID
	seen := make(map[discord.UserID]bool)
	for _, m := range msgs {
		if seen[m.Author.ID] {
			continue
		}
		seen[m.Author.ID] = true
		if _, err := c.st.Cabinet.Member(guildID, m.Author.ID); err != nil {
			c.st.MemberState.RequestMember(guildID, m.Author.ID)
		}
	}
}

func (c *chatView) markRead(chID discord.ChannelID) {
	if c.demo {
		return
	}
	if last := c.st.LastMessage(chID); last.IsValid() {
		go c.st.ReadState.MarkRead(chID, last)
		c.trackAck(chID)
	}
}

// seen marks the channel read as the user sees it, unless they read without
// marking.
func (c *chatView) seen(chID discord.ChannelID) {
	// Marked unread by hand, it stays so while it is open, as in Discord.
	if chID == c.heldUnread {
		return
	}
	if !c.u.app.GhostRead {
		c.ackSoon(chID)
	}
}

func (c *chatView) windowFocused() {
	c.refreshCurrentChat()
	if c.u.focused && c.selChannel != nil && !c.detached {
		c.seen(c.selChannel.ID)
	}
}

func (c *chatView) setTitle(title string) {
	c.u.win.Option(app.Title(title))
}

// apply updates the chat with a gateway event.
func (c *chatView) apply(ev gateway.Event) {
	if c.closed {
		return
	}
	sel := c.selChannel
	defer c.recordRefreshEvent(ev)
	c.noteInbox(ev)
	// The unread mark of the server it happened in is worked out again.
	// So are the conversations with unread messages, for one outside them.
	if g, ok := eventGuild(ev); ok {
		delete(c.guildBadges, g)
		delete(c.inviteChs, g)
	} else if unreadEvent(ev) {
		c.dmUnread = cachedDMs{}
	}
	switch ev := ev.(type) {
	case *gateway.MessageCreateEvent:
		if sel != nil && ev.ChannelID == sel.ID {
			// Over older messages, new ones wait for the jump to the present.
			// The faded copy shown while sending gives way to it.
			if ev.Nonce != "" && ev.Author.ID == c.me.ID {
				if _, ok := c.echoes[ev.Nonce]; ok {
					real := ev.Message
					c.replaceEcho(ev.Nonce, &real)
				}
			}
			if !c.detached && !slices.ContainsFunc(c.messages, func(m discord.Message) bool { return m.ID == ev.ID }) {
				c.messages = append(c.messages, ev.Message)
				c.keepForExport()
				c.trimOpenMessages()
			}
			delete(c.typers, ev.Author.ID)
			// Reading older history, a new message is not seen yet: it is
			// marked read when the chat is back at the present, as Discord
			// only acks a chat scrolled to its end.
			if c.u.focused && !c.detached {
				c.seen(sel.ID)
			}
		}
		if ev.Author.ID != c.me.ID && (sel == nil || ev.ChannelID != sel.ID || !c.u.focused) {
			if c.notifies(&ev.Message) {
				c.u.notify()
			}
		}
		if !c.selGuild.IsValid() && !ev.GuildID.IsValid() {
			// A new message moves the conversation to the top.
			c.rebuildRows()
		}
	case *gateway.MessageUpdateEvent:
		for i := range c.messages {
			if c.messages[i].ID == ev.ID {
				c.noteEdit(c.messages[i], ev.Message)
				c.messages[i] = ev.Message
				delete(c.selectables, ev.ID)
				delete(c.richStates, ev.ID)
			}
		}
	case *gateway.MessageDeleteEvent:
		c.messageDeleted(ev.ID)
	case *gateway.MessageDeleteBulkEvent:
		for _, id := range ev.IDs {
			c.messageDeleted(id)
		}
	case *gateway.MessageReactionAddEvent:
		c.reactionEvent(ev.ChannelID, ev.MessageID, ev.Emoji, ev.UserID, true)
	case *gateway.MessageReactionRemoveEvent:
		c.reactionEvent(ev.ChannelID, ev.MessageID, ev.Emoji, ev.UserID, false)
	case *gateway.MessageReactionRemoveAllEvent:
		if sel != nil && ev.ChannelID == sel.ID {
			if i := c.messageIndex(ev.MessageID); i >= 0 {
				c.messages[i].Reactions = nil
			}
		}
	case *gateway.MessageReactionRemoveEmojiEvent:
		if sel != nil && ev.ChannelID == sel.ID {
			if i := c.messageIndex(ev.MessageID); i >= 0 {
				c.messages[i].Reactions = slices.DeleteFunc(c.messages[i].Reactions, func(r discord.Reaction) bool {
					return emojiKey(r.Emoji) == emojiKey(ev.Emoji)
				})
			}
		}
	case *gateway.TypingStartEvent:
		if sel != nil && ev.ChannelID == sel.ID && ev.UserID != c.me.ID {
			c.typers[ev.UserID] = time.Now().Add(10 * time.Second)
			time.AfterFunc(10*time.Second+100*time.Millisecond, c.u.win.Invalidate)
		}
	case *gateway.GuildCreateEvent:
		if !slices.Contains(c.guildOrder, ev.ID) {
			c.guildOrder = append([]discord.GuildID{ev.ID}, c.guildOrder...)
			c.syncFolders()
		}
	case *gateway.GuildDeleteEvent:
		c.guildOrder = slices.DeleteFunc(c.guildOrder, func(id discord.GuildID) bool { return id == ev.ID })
		c.syncFolders()
		if c.selGuild == ev.ID {
			c.selectGuild(discord.NullGuildID)
		}
	case *gateway.GuildMembersChunkEvent:
		c.rebuildRows()
		// The members found while typing @ arrive this way.
		c.rebuildMentions()
	case *gateway.VoiceStateUpdateEvent:
		c.voiceSounds(ev)
		c.voiceExtras(ev)
		c.noteCallVoice(ev.VoiceState)
		c.rebuildRows()
	case *gateway.ChannelCreateEvent, *gateway.ChannelUpdateEvent, *gateway.ChannelDeleteEvent:
		c.rebuildRows()
	}
	c.applyThreadEvent(ev)
	// Read states, member names and the rest are read while laying out, so
	// the next frame shows them.
}

func (c *chatView) update(gtx layout.Context) {
	c.updateGuildDrag(gtx)
	if c.openFolders == nil {
		c.openFolders = make(map[int64]bool)
		c.folderClicks = make(map[int64]*widget.Clickable)
	}
	for _, f := range c.folders {
		if f.ID != 0 && clickOf(c.folderClicks, f.ID).Clicked(gtx) {
			c.openFolders[f.ID] = !c.openFolders[f.ID]
		}
	}
	if c.homeClick.Clicked(gtx) && c.selGuild.IsValid() {
		c.selectGuild(discord.NullGuildID)
	}
	for _, id := range c.guildOrder {
		if c.click(discord.Snowflake(id)).Clicked(gtx) && id != c.selGuild {
			c.selectGuild(id)
		}
	}
	for _, r := range c.rows {
		if r.kind == rowVoiceMember {
			continue
		}
		if !c.click(discord.Snowflake(r.ch.ID)).Clicked(gtx) {
			continue
		}
		switch r.kind {
		case rowCategory:
			c.collapsed[r.ch.ID] = !c.collapsed[r.ch.ID]
			c.rebuildRows()
		case rowText, rowDM, rowThread:
			c.selectChannel(r.ch)
		case rowGuildInfo:
			c.openGuildInfo(r.ch.ID)
		case rowHome:
			if r.ch.ID == requestsRowID {
				c.openHome(homeRequests)
			} else {
				c.openHome(homeFriends)
			}
		case rowVoice:
			// One the user may not see cannot be joined: what is known of
			// it shows instead.
			if c.hiddenChannel(r.ch) {
				c.selectChannel(r.ch)
				break
			}
			c.joinVoice(r.ch)
			c.openCall(r.ch)
		}
		break
	}
	for id, cl := range c.voiceChatBtns {
		if cl.Clicked(gtx) {
			if ch, err := c.st.Cabinet.Channel(id); err == nil {
				c.selectChannel(*ch)
			}
		}
	}
	for id, cl := range c.voiceGearBtns {
		if cl.Clicked(gtx) {
			// Its settings, for who may change it, as in Discord.
			if ch, err := c.st.Cabinet.Channel(id); err == nil && c.canEditChannel(*ch) {
				c.openChannelSettings(id)
			} else {
				c.openVoiceChannelMenu(id)
			}
		}
	}
	c.updateChannelButtons(gtx)
	for id, cl := range c.voiceClicks {
		for {
			click, ok := cl.Update(gtx)
			if !ok {
				break
			}
			c.voiceRowClicked(id, click.NumClicks)
		}
	}
	c.updateComponents(gtx)
	if c.selfClick.Clicked(gtx) {
		if c.profile != nil && c.profile.self {
			c.profile = nil
		} else {
			c.openProfile(c.me, discord.NullGuildID)
		}
	}
	if c.firstBtn.Clicked(gtx) {
		c.jumpToFirst()
	}
	if c.callBtn.Clicked(gtx) && c.selChannel != nil {
		c.callChannel(*c.selChannel, false)
	}
	if c.videoCallBtn.Clicked(gtx) && c.selChannel != nil {
		c.callChannel(*c.selChannel, true)
	}
	if c.membersToggle.Clicked(gtx) {
		c.showMembers = !c.showMembers
		if c.showMembers {
			c.trackMemberList()
		}
	}
	c.updateThreadButtons(gtx)
	if ch := c.selChannel; ch != nil {
		for _, r := range c.memberRows {
			if r.member != nil && c.userClick(r.member.User.ID).Clicked(gtx) {
				c.openProfile(r.member.User, ch.GuildID)
			}
		}
		for _, m := range c.messages {
			if c.msgClick(m.ID, 0).Clicked(gtx) || c.msgClick(m.ID, 1).Clicked(gtx) {
				c.openProfile(m.Author, ch.GuildID)
			}
		}
		if c.titleClick.Clicked(gtx) && ch.Type == discord.DirectMessage && len(ch.DMRecipients) > 0 {
			c.openProfile(ch.DMRecipients[0], discord.NullGuildID)
		}
	}
	c.updateMultiSelect(gtx)
	c.updateComposer(gtx)
}

func (c *chatView) layout(gtx layout.Context) layout.Dimensions {
	if ch := c.selChannel; ch != nil {
		c.openChannel.Store(uint64(ch.ID))
	} else {
		c.openChannel.Store(0)
	}
	c.openGuild.Store(uint64(c.selGuild))
	c.trackPointer(gtx)
	c.update(gtx)
	c.updateUnreadKeys(gtx)
	c.updateNavKeys(gtx)
	if c.u.chat != c {
		// Logged out while handling input.
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	c.updateSelectionKeys(gtx)
	if c.copyText != "" {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(strings.ReplaceAll(c.copyText, wordJoiner, "")))})
		c.copyText = ""
	}
	if c.cset.open {
		dims := c.layoutChannelSettings(gtx)
		if c.u.chat == c {
			c.layoutOverlays(gtx)
		}
		return dims
	}
	if c.gset.open {
		dims := c.layoutGuildSettings(gtx)
		if c.u.chat == c {
			c.layoutOverlays(gtx)
		}
		return dims
	}
	if c.settings.open {
		dims := c.layoutSettings(gtx)
		if c.u.chat == c {
			c.layoutOverlays(gtx)
		}
		return dims
	}
	if c.call.open && c.call.full {
		// The call fills the screen, without the columns.
		dims := pane(gtx, rgb(0x000000), gtx.Constraints.Max.X, c.layoutCall)
		c.layoutOverlays(gtx)
		return dims
	}
	// A picture or video seen whole hides what is behind it: that is not
	// drawn, for a moving picture redraws the window each frame, which
	// with all of it behind took a whole core.
	if c.viewer != nil || (c.video != nil && c.video.visible()) {
		paint.FillShape(gtx.Ops, rgb(0x000000), clip.Rect{Max: gtx.Constraints.Max}.Op())
		c.viewerOnly = true
		c.layoutOverlays(gtx)
		c.viewerOnly = false
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	// Before the results are drawn, which takes their clicks.
	c.updateSearch(gtx)
	c.layoutColumns(gtx)
	c.layoutComposerPopups(gtx)
	c.layoutOverlays(gtx)
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// layoutOverlays draws what opens over the columns: cards, viewers, forms
// and menus.
func (c *chatView) layoutOverlays(gtx layout.Context) {
	// Under a viewer, only what opens over it is drawn.
	if !c.viewerOnly && c.profile != nil {
		c.layoutProfile(gtx)
	}
	if !c.viewerOnly && c.tagCard != nil {
		c.layoutTagCard(gtx)
	}
	if !c.viewerOnly && c.expr != nil {
		c.layoutExprCard(gtx)
	}
	if l := &c.voiceLog; !c.viewerOnly && l.open && l.panelW > 0 {
		pgtx := gtx
		w := l.panelW - gtx.Dp(16)
		pgtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Dp(240))}
		if at, below := c.voiceLogAt(gtx); below {
			drawBelow(gtx, pgtx, at, l, c.layoutVoiceLog)
		} else {
			drawAbove(gtx, pgtx, at, l, c.layoutVoiceLog)
		}
	}
	if !c.viewerOnly && c.imgEdit != nil {
		c.layoutImageEditor(gtx)
	}
	if !c.viewerOnly && c.incoming != nil {
		c.layoutIncomingCall(gtx)
	}
	if c.viewer != nil {
		c.layoutViewer(gtx)
	}
	if c.video != nil && c.video.visible() {
		c.layoutVideoViewer(gtx)
	}
	if c.act.deleting != nil {
		c.layoutDeleteConfirm(gtx)
	}
	c.layoutBulkDeleteConfirm(gtx)
	c.layoutSchedule(gtx)
	if c.inter.modal != nil {
		c.layoutModal(gtx)
	}
	if c.guild.popup != popupNone {
		c.layoutGuildPopup(gtx)
	}
	if c.newChannel.open {
		c.layoutCreateChannel(gtx)
	}
	if c.newThread.open {
		c.layoutCreateThread(gtx)
	}
	if c.fwd.open {
		c.layoutForward(gtx)
	}
	c.layoutSearchMenu(gtx)
	c.layoutInbox(gtx)
	c.layoutPins(gtx)
	c.layoutClips(gtx)
	c.layoutLiveHover(gtx)
	c.layoutFeedPopout(gtx)
	c.layoutFeedAbout(gtx)
	c.layoutTextViewer(gtx)
	c.preloadPicker(gtx)
	// What the popped-out call opened shows in its window.
	if !c.u.popped() || !c.u.popout.overlay {
		if c.u.voice.picker.open {
			c.layoutStreamPicker(gtx)
		}
		c.layoutMenu(gtx)
	}
	c.watchPointer(gtx)
}

func (c *chatView) layoutGuilds(gtx layout.Context) layout.Dimensions {
	// The first element is the button for direct messages, then the
	// conversations with unread messages, as on Discord, then the servers.
	dms := c.unreadDMs()
	head := 1 + len(dms)
	n := 0
	for _, f := range c.folders {
		n += len(f.Guilds)
	}
	if n != len(c.guildOrder) {
		c.syncFolders()
	}
	entries := c.guildEntries()
	across := c.serversAcross()
	c.guildList.Axis = layout.Vertical
	if across {
		c.guildList.Axis = layout.Horizontal
		c.updateGuildWheel(gtx)
	} else {
		c.updateGuildHover(gtx)
	}
	elem := func(gtx layout.Context, i int) layout.Dimensions {
		if i < head {
			var dims layout.Dimensions
			if i == 0 {
				unread := c.dmsUnread()
				// Discord's logo, Clyde, as on Discord's home button: in
				// the text's color, white on the brand's when selected or
				// hovered.
				dims = c.guildButton(gtx, &c.homeClick, !c.selGuild.IsValid(), unread, c.incomingRequests(), nil, func(gtx layout.Context, active bool) layout.Dimensions {
					bg, fg := colorSidebar, colorText
					if active {
						bg, fg = colorAccent, rgb(0xffffff)
					}
					return circleIcon(gtx, bg, fg, dcIconClyde)
				})
			} else {
				dims = c.layoutUnreadDM(gtx, dms[i-1])
			}
			if i < head-1 {
				return dims
			}
			// A line separates the servers from the direct messages.
			if across {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dims }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						w, h := gtx.Dp(2), gtx.Dp(32)
						return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							paint.FillShape(gtx.Ops, colorSelected, clip.Rect{Max: image.Pt(w, h)}.Op())
							return layout.Dimensions{Size: image.Pt(w, h)}
						})
					}),
				)
			}
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dims }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w, h := gtx.Dp(32), gtx.Dp(2)
					return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						paint.FillShape(gtx.Ops, colorSelected, clip.Rect{Max: image.Pt(w, h)}.Op())
						return layout.Dimensions{Size: image.Pt(w, h)}
					})
				}),
			)
		}
		return c.layoutGuildEntry(gtx, entries[i-head])
	}
	var dims layout.Dimensions
	if across {
		// Across, its own bar on the side away from the window's edge, and
		// the wheel over all of it on top.
		dims = c.guildList.List.Layout(gtx, len(entries)+head, elem)
		c.guildWheelArea(gtx, dims.Size)
	} else {
		dims = c.guildList.List.Layout(gtx, len(entries)+head, elem)
		c.guildHoverArea(gtx, dims.Size)
	}
	c.guildDropArea(gtx, head)
	// Last, over all the strip's other handlers, for its press to be its
	// own.
	c.layoutGuildStripBar(gtx, dims.Size, len(entries)+head)
	return dims
}

// guildButton lays out one entry of the server column, with the pill on its
// left that marks the selected and unread servers.
// mentions is the number on the red pill at its bottom right, and corner a
// badge at its top right, such as the voice one, as on Discord.
func (c *chatView) guildButton(gtx layout.Context, click *widget.Clickable, selected bool, unread ningen.UnreadIndication, mentions int, corner layout.Widget, w func(gtx layout.Context, active bool) layout.Dimensions) layout.Dimensions {
	btn := func(gtx layout.Context) layout.Dimensions {
		return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			dims := w(gtx, selected || click.Hovered())
			// The number of mentions on a red pill at the bottom
			// right, ringed in the column's color.
			if mentions > 0 {
				macro := op.Record(gtx.Ops)
				bd := outlinedBadge(gtx, c, mentions)
				call := macro.Stop()
				t := op.Offset(image.Pt(dims.Size.X-bd.Size.X+gtx.Dp(4), dims.Size.Y-bd.Size.Y+gtx.Dp(4))).Push(gtx.Ops)
				call.Add(gtx.Ops)
				t.Pop()
			}
			if corner != nil {
				macro := op.Record(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints.Min = image.Point{}
				bd := corner(cgtx)
				call := macro.Stop()
				t := op.Offset(image.Pt(dims.Size.X-bd.Size.X+gtx.Dp(4), -gtx.Dp(4))).Push(gtx.Ops)
				call.Add(gtx.Ops)
				t.Pop()
			}
			return dims
		})
	}
	// pillLen is the length of the pill, none for a server read.
	pillLen := func(gtx layout.Context) int {
		switch {
		case selected:
			return gtx.Dp(40)
		case click.Hovered():
			return gtx.Dp(20)
		case unread != ningen.ChannelRead:
			return gtx.Dp(8)
		}
		return 0
	}
	if c.serversAcross() {
		// Along a strip, the pill lies at the strip's outer edge, half out
		// of the window as at the column's left.
		bottom := c.paneLayout().Servers == placeBottom
		return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Stack{Alignment: layout.N}.Layout(gtx,
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
					return layout.W.Layout(gtx, btn)
				}),
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					if h := pillLen(gtx); h > 0 {
						x, y := (gtx.Constraints.Min.X-h)/2, 0
						if bottom {
							y = gtx.Constraints.Min.Y
						}
						r := image.Rect(x, y-gtx.Dp(4), x+h, y+gtx.Dp(4))
						paint.FillShape(gtx.Ops, colorHeader, clip.UniformRRect(r, gtx.Dp(4)).Op(gtx.Ops))
					}
					return layout.Dimensions{Size: gtx.Constraints.Min}
				}),
			)
		})
	}
	return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Stack{Alignment: layout.W}.Layout(gtx,
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.N.Layout(gtx, btn)
			}),
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				h := pillLen(gtx)
				if h == 0 {
					return layout.Dimensions{Size: gtx.Constraints.Min}
				}
				y := (gtx.Constraints.Min.Y - h) / 2
				r := image.Rect(-gtx.Dp(4), y, gtx.Dp(4), y+h)
				paint.FillShape(gtx.Ops, colorHeader, clip.UniformRRect(r, gtx.Dp(4)).Op(gtx.Ops))
				// The pill fills the stack: with no size, the stack would
				// center it and move it down by half the button.
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
		)
	})
}

func (c *chatView) dmsUnread() ningen.UnreadIndication {
	// Friend requests waiting for an answer count as mentions, as in Discord.
	if c.incomingRequests() > 0 {
		return ningen.ChannelMentioned
	}
	if len(c.unreadDMs()) > 0 {
		return ningen.ChannelMentioned
	}
	return ningen.ChannelRead
}

func (c *chatView) layoutChannels(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	title := "Direct messages"
	if c.selGuild.IsValid() {
		if g, err := c.st.Cabinet.Guild(c.selGuild); err == nil {
			title = g.Name
		}
	}
	panel := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		d := c.layoutUserPanel(gtx)
		// The voice history opens by it, as wide as the channels.
		c.voiceLog.panelH, c.voiceLog.panelW = d.Size.Y, d.Size.X
		return d
	})
	// The user panel goes under the header when moved to the top.
	none := layout.Rigid(func(layout.Context) layout.Dimensions { return layout.Dimensions{} })
	top, bottom := none, panel
	if c.userPanelTop() {
		top, bottom = panel, none
	}
	if c.panelReserve > 0 {
		// The panel floats over the bottom, laid out with the columns:
		// the channels leave it its room.
		bottom = layout.Rigid(layout.Spacer{Height: unit.Dp(float32(c.panelReserve) / gtx.Metric.PxPerDp)}.Layout)
	}
	// A server's header is drawn last, over its banner, which is drawn
	// over the top of the channels.
	var guildHeader op.CallOp
	headerW := 0
	banner := c.selGuild.IsValid() && c.guildBannerURL() != ""
	defer func() {
		if headerW > 0 {
			c.layoutGuildBanner(gtx, headerW)
			guildHeader.Add(gtx.Ops)
		}
	}()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if c.selGuild.IsValid() {
				m := op.Record(gtx.Ops)
				dims := c.layoutGuildHeader(gtx, title)
				guildHeader, headerW = m.Stop(), dims.Size.X
				return dims
			}
			return header(gtx, th, title)
		}),
		top,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			// Channels, categories and people in voice can be dragged,
			// read before the rows take their clicks.
			c.updateChannelDrag(gtx)
			if c.rowHeights == nil {
				c.rowHeights = make(map[int]int)
			}
			dims := listLayout(gtx, th, &c.channelList, len(c.rows), func(gtx layout.Context, i int) layout.Dimensions {
				top := unit.Dp(2)
				// The channels start under the banner, which reaches past
				// their header.
				if i == 0 && banner {
					top += guildBannerH - 48
				}
				dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: top}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutRow(gtx, c.rows[i], i == 0)
				})
				c.rowHeights[i] = dims.Size.Y
				return dims
			})
			c.channelDropArea(gtx)
			return dims
		}),
		bottom,
	)
}

func (c *chatView) layoutRow(gtx layout.Context, r channelRow, first bool) layout.Dimensions {
	th := c.u.th
	switch r.kind {
	case rowHome:
		return c.layoutHomeRow(gtx, r)
	case rowGuildInfo:
		return c.layoutGuildInfoRow(gtx, r)
	case rowThread:
		return c.layoutThreadRow(gtx, r)
	case rowCategory:
		// As on Discord: 16 dp above, the name as written, in line with the
		// channels' icons, and the arrow after it.
		top := unit.Dp(14)
		if first {
			top = 6
		}
		dims := layout.Inset{Top: top, Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			cl := c.click(discord.Snowflake(r.ch.ID))
			return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				col := colorMuted
				if cl.Hovered() {
					col = colorText
				}
				ic := iconExpand
				if c.collapsed[r.ch.ID] {
					ic = iconFold
				}
				return centerIn(gtx, 24, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							// The name takes only its width, for the arrow
							// to follow it, and leaves the arrow its room.
							gtx.Constraints.Max.X = max(gtx.Constraints.Max.X-gtx.Dp(16), 0)
							return oneLine(label(th, 14, col, r.label)).Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, ic, 12, col) }),
					)
				})
			})
		})
		if rightClicked(gtx, c.rightTag("ch"+r.ch.ID.String()), dims.Size) {
			c.openChannelMenu(r.ch)
		}
		return dims
	case rowVoiceMember:
		cl := clickOf(c.voiceClicks, r.user)
		// In 28 more than a channel, for the picture to line up with the
		// channels' names, as on Discord.
		dims := layout.Inset{Left: unit.Dp(28)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			dims := cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				return c.layoutVoiceMember(gtx, r, cl.Hovered())
			})
			// Hovering someone who streams shows their stream, as Discord.
			c.trackLiveRow(gtx, r, dims.Size, cl.Hovered())
			return dims
		})
		c.voiceRowMenu(gtx, r, dims.Size)
		return dims
	}

	selected := c.selChannel != nil && c.selChannel.ID == r.ch.ID || c.call.open && r.kind == rowVoice && c.call.channel == r.ch.ID
	unread := ningen.ChannelRead
	if r.kind != rowVoice {
		unread = c.channelUnread(r.ch.ID)
	}
	inVoice := r.kind == rowVoice && c.u.voiceChannel() == r.ch.ID
	// A channel's row is 34 dp high, as on Discord: 4 above and below a line
	// of 24, and the 2 between rows.
	pad := unit.Dp(4)
	if r.kind == rowDM {
		pad = 6
	}
	dims := rowItemPad(gtx, c.click(discord.Snowflake(r.ch.ID)), pad, func(gtx layout.Context, hovered bool) layout.Dimensions {
		// A channel the user may not see, listed as they chose, is dimmed.
		if (r.kind == rowText || r.kind == rowVoice) && c.hiddenChannel(r.ch) && !hovered {
			defer paint.PushOpacity(gtx.Ops, 0.45).Pop()
		}
		col := colorMuted
		if selected || hovered || unread != ningen.ChannelRead || inVoice {
			col = colorHeader
		}
		name := label(th, 16, col, r.label)
		if unread != ningen.ChannelRead {
			name = bold(name)
		}
		row := layout.Flex{Alignment: layout.Middle}.Layout
		if r.kind == rowText || r.kind == rowVoice && c.voiceStatuses[r.ch.ID] == "" {
			row = func(gtx layout.Context, children ...layout.FlexChild) layout.Dimensions {
				return centerIn(gtx, 24, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
				})
			}
		}
		return row(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				switch r.kind {
				case rowDM:
					return c.dmAvatar(gtx, r, selected, hovered)
				case rowVoice:
					// As in Discord: near white in the channel the user is
					// in, green where people are or an event goes on.
					col := colorChannel
					switch {
					case inVoice:
						col = colorHeader
					case c.voiceChannelActive(r.ch):
						col = colorPositive
					}
					// Discord's own icons, the private ones with their lock.
					ic := dcIconVoice
					if privateChannel(r.ch) || c.hiddenChannel(r.ch) {
						ic = dcIconVoiceLocked
					}
					return ic.Layout(gtx, 20, col)
				default:
					if isForum(r.ch.Type) {
						return locked(gtx, privateChannel(r.ch) || c.hiddenChannel(r.ch), forumSign)
					}
					return c.textChannelIcon(r.ch).Layout(gtx, 20, colorChannel)
				}
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				// A voice channel says under its name what it is about.
				status := c.voiceStatuses[r.ch.ID]
				if r.kind != rowVoice || status == "" {
					return oneLine(name).Layout(gtx)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(oneLine(name).Layout),
					layout.Rigid(oneLine(label(th, 12, colorMuted, status)).Layout),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// How long a voice channel has had people in it, where its
				// buttons are not.
				if r.kind != rowVoice || hovered {
					return layout.Dimensions{}
				}
				return c.layoutVoiceTime(gtx, r.ch.ID)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// A channel's buttons, as Discord shows them: a voice
				// channel's chat and settings, a text channel's invite
				// and settings.
				if r.kind != rowVoice && r.kind != rowText || !hovered || !r.ch.GuildID.IsValid() {
					return layout.Dimensions{}
				}
				small := func(cl *widget.Clickable, ic *svgIcon) layout.FlexChild {
					return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							col := colorMuted
							if cl.Hovered() {
								col = colorHeader
							}
							return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return icon(gtx, ic, 16, col)
							})
						})
					})
				}
				if c.voiceChatBtns == nil {
					c.voiceChatBtns = make(map[discord.ChannelID]*widget.Clickable)
					c.voiceGearBtns = make(map[discord.ChannelID]*widget.Clickable)
				}
				if r.kind == rowText {
					m := &c.chmenu
					if m.invite == nil {
						m.invite = make(map[discord.ChannelID]*widget.Clickable)
						m.gear = make(map[discord.ChannelID]*widget.Clickable)
					}
					var btns []layout.FlexChild
					if c.can(r.ch.ID, discord.PermissionCreateInstantInvite) {
						btns = append(btns, small(clickOf(m.invite, r.ch.ID), iconMenuInvite))
					}
					if c.canEditChannel(r.ch) {
						btns = append(btns, small(clickOf(m.gear, r.ch.ID), iconSettings))
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, btns...)
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					small(clickOf(c.voiceChatBtns, r.ch.ID), iconHome),
					small(clickOf(c.voiceGearBtns, r.ch.ID), iconSettings),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if unread != ningen.ChannelMentioned {
					return layout.Dimensions{}
				}
				// Conversations show how many messages wait, servers a dot.
				if r.kind == rowDM {
					if n := c.dmUnreadCount(r.ch.ID); n > 0 {
						return countBadge(gtx, c.u, n)
					}
				}
				return dot(gtx, colorRed, 8)
			}),
		)
	}, selected, r.kind == rowDM && unread != ningen.ChannelRead)
	// An unread channel has the white pill at the column's left edge, half
	// out of it, as Discord's; the row is 8 dp in from that edge.
	if r.kind != rowDM && unread != ningen.ChannelRead && !selected {
		s := gtx.Dp(8)
		y := (dims.Size.Y - s) / 2
		x := -gtx.Dp(8) - s/2
		paint.FillShape(gtx.Ops, colorHeader, clip.UniformRRect(image.Rect(x, y, x+s, y+s), s/2).Op(gtx.Ops))
	}
	if r.ch.GuildID.IsValid() && rightClicked(gtx, c.rightTag("ch"+r.ch.ID.String()), dims.Size) {
		c.openChannelMenu(r.ch)
	}
	return dims
}

// layoutVoiceMember is someone in a voice channel, under it, as Discord's
// row: 32 high, their picture, their name, white while hovered or
// speaking, whether they are muted, and LIVE while they stream.
func (c *chatView) layoutVoiceMember(gtx layout.Context, r channelRow, hovered bool) layout.Dimensions {
	th := c.u.th
	ring := colorChannels
	// No box, as on Discord; over a background picture, a see-through dark
	// one, for the names to read.
	bg := colorT{}
	if c.pictureShown {
		bg = withAlpha(rgb(0x000000), 0xa8)
	}
	if hovered {
		bg, ring = withAlpha(colorHover, 0xd8), colorHover
	}
	return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			col := colorChannel
			if hovered || c.u.voiceSpeaking(r.user) {
				col = colorHeader
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					dims := c.u.picture(gtx, r.avatar, 24, colorFor(uint64(r.user)), r.label, -1)
					c.voiceRing(gtx, r.user, dims.Size.X, ring)
					return dims
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				// The name, with the server tag beside it, as in the
				// member list.
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if slices.Contains(c.u.app.HiddenVoiceNames, r.ch.ID) {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
					}
					m := discord.Member{User: c.voiceUser(r)}
					dims := c.layoutMemberName(gtx, &m, r.ch.GuildID, medium(label(th, 14, col, r.label)), roleLook{})
					// The whole width, for what follows to stay at the right.
					dims.Size.X = gtx.Constraints.Max.X
					return dims
				}),
				// As Discord's: mute and deafen, an Activity, LIVE, then
				// apart the game's icon.
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return voiceListIcons(gtx, r.vs, colorChannel)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutVoiceApps(gtx, r.ch.GuildID, r.user, col)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !r.live {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return livePill(gtx, th)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutVoiceGame(gtx, r.ch.GuildID, r.user, col)
				}),
			)
		})
	})
}

// voiceUser is the user of a voice member row.
func (c *chatView) voiceUser(r channelRow) discord.User {
	if m, err := c.st.Cabinet.Member(r.ch.GuildID, r.user); err == nil && m.User.ID.IsValid() {
		return m.User
	}
	if u, err := c.st.Cabinet.User(r.user); err == nil {
		return *u
	}
	return discord.User{ID: r.user, Username: r.label}
}

// dmAvatar is the picture of a conversation: the other person's avatar with
// their status, or the icon of a group.
func (c *chatView) dmAvatar(gtx layout.Context, r channelRow, selected, hovered bool) layout.Dimensions {
	ring := colorSidebar
	switch {
	case selected:
		ring = colorSelected
	case hovered:
		ring = colorHover
	}
	if r.ch.Type == discord.DirectMessage && len(r.ch.DMRecipients) > 0 {
		return c.avatarStatus(gtx, r.ch.DMRecipients[0], discord.NullGuildID, 32, ring)
	}
	url := ""
	if r.ch.Icon != "" {
		url = cdnSize(r.ch.IconURLWithType(discord.PNGImage))
	}
	return c.u.picture(gtx, url, 32, colorFor(uint64(r.ch.ID)), r.label, -1)
}

// layoutUserPanel shows who is logged in at the bottom of the channels, with
// the voice controls. Clicking the user opens their profile, whose menu has
// the logout.
func (c *chatView) layoutUserPanel(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(c.u.layoutVoicePanel),
		layout.Rigid(c.layoutGameBar),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			// Floating, the panel is 56 high, as the box to write beside it.
			h := gtx.Dp(52)
			if c.panelFloats {
				h = gtx.Dp(56)
			}
			size := image.Pt(gtx.Constraints.Max.X, h)
			paint.FillShape(gtx.Ops, colorPanel, clip.Rect{Max: size}.Op())
			// The user's nameplate behind it all, as on Discord.
			plate := false
			if col := c.me.Collectibles; col != nil && col.Nameplate != nil && col.Nameplate.Asset != "" {
				if img := c.u.images.frame(gtx, col.Nameplate.URL(), gtx.Dp(480)); img != nil {
					igtx := gtx
					igtx.Constraints = layout.Exact(size)
					st := clip.Rect{Max: size}.Push(gtx.Ops)
					widget.Image{Src: *img, Fit: widget.Cover, Position: layout.E}.Layout(igtx)
					st.Pop()
					plate = true
				}
			}
			gtx.Constraints = layout.Exact(size)
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					// The avatar and name open the user's own profile.
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						// A right click opens the user's menu: status, quitting,
						// logging out.
						if rightClicked(gtx, c.rightTag("self"), image.Pt(gtx.Constraints.Max.X, gtx.Dp(48))) {
							c.profile = nil
							c.openMenu(c.pointerAt, 240, c.selfMenuItems)
						}
						return c.selfClick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							hovered := c.selfClick.Hovered()
							bg := colorPanel
							if hovered {
								bg = colorHover
							}
							// Over a nameplate, only the hover is drawn, and
							// see-through, for the plate to show.
							rbg := bg
							if plate {
								rbg = colorT{}
								if hovered {
									rbg = withAlpha(colorHover, 0xb0)
								}
							}
							return rounded(gtx, rbg, 8, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(2), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										// In a server, the user shows as there: with
										// its avatar, name and decoration.
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											guildID := c.selGuild
											url := cdnSize(c.me.AvatarURLWithType(discord.PNGImage))
											if guildID.IsValid() {
												url = c.authorAvatarURL(guildID, c.me)
											}
											dims := c.u.picture(gtx, url, 32, colorFor(uint64(c.me.ID)), c.me.DisplayOrUsername(), -1)
											if d := c.me.AvatarDecoration; d != nil && d.Asset != "" {
												c.u.decoration(gtx, d.URL(false), dims.Size.X)
											}
											c.voiceRing(gtx, c.me.ID, dims.Size.X, bg)
											statusDot(gtx, c.status(discord.NullGuildID, c.me.ID), dims.Size.X, bg)
											return dims
										}),
										layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											// As Discord's: the name plain, without the
											// role's color or tags, and under it the
											// status, the username under the pointer.
											sub := statusName(c.status(discord.NullGuildID, c.me.ID))
											if hovered {
												sub = c.me.Username
											}
											name := c.me.DisplayOrUsername()
											if guildID := c.selGuild; guildID.IsValid() {
												if mm, err := c.st.Cabinet.Member(guildID, c.me.ID); err == nil {
													name = c.memberName(guildID, c.me.ID, mm)
												}
											}
											return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													// In the user's own style, as Discord's panel.
													return styledName(gtx, oneLine(medium(label(th, 14, colorHeader, name))), c.me, roleLook{})
												}),
												layout.Rigid(oneLine(medium(label(th, 12, colorMuted, sub))).Layout),
											)
										}),
									)
								})
							})
						})
					}),
					// Logging out is in the menu of the user's own profile,
					// away from the voice buttons, where it is easy to hit.
					layout.Rigid(c.layoutVoiceLogButton),
					layout.Rigid(c.u.layoutVoiceButtons),
				)
			})
		}),
	)
}

// iconButton is a square button showing ic, colored hover when hovered.
func iconButton(gtx layout.Context, click *widget.Clickable, ic *svgIcon, c, hover colorT) layout.Dimensions {
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		size := gtx.Dp(32)
		r := image.Rectangle{Max: image.Pt(size, size)}
		if click.Hovered() {
			paint.FillShape(gtx.Ops, colorHover, clip.UniformRRect(r, gtx.Dp(4)).Op(gtx.Ops))
			c = hover
		}
		gtx.Constraints = layout.Exact(r.Max)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return icon(gtx, ic, 20, c)
		})
	})
}

// svgButton is iconButton with one of Discord's icons.
func svgButton(gtx layout.Context, click *widget.Clickable, ic *svgIcon, c, hover colorT) layout.Dimensions {
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		size := gtx.Dp(32)
		r := image.Rectangle{Max: image.Pt(size, size)}
		if click.Hovered() {
			paint.FillShape(gtx.Ops, colorHover, clip.UniformRRect(r, gtx.Dp(8)).Op(gtx.Ops))
			c = hover
		}
		gtx.Constraints = layout.Exact(r.Max)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return ic.Layout(gtx, 20, c)
		})
	})
}

// circleIcon is ic in fg centered in a 48dp rounded square of color bg.
func circleIcon(gtx layout.Context, bg, fg colorT, ic *svgIcon) layout.Dimensions {
	size := gtx.Dp(48)
	radius := gtx.Dp(16)
	r := image.Rectangle{Max: image.Pt(size, size)}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(r, radius).Op(gtx.Ops))
	gtx.Constraints = layout.Exact(r.Max)
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return icon(gtx, ic, 24, fg)
	})
	return layout.Dimensions{Size: r.Max}
}

// A busy channel left open for hours gathered every message said in it, and
// the state of each (its spans, its selection, its clicks). While the newest
// are shown, the oldest go past openMessagesMax, a hundred at a time;
// scrolling up loads them again.
const (
	openMessagesMax  = 600
	openMessagesKeep = 500
)

// trimOpenMessages lets the oldest messages of the open channel go, when
// there are too many and the list is at its newest.
func (c *chatView) trimOpenMessages() {
	if len(c.messages) <= openMessagesMax || c.messageList.Position.BeforeEnd || c.loadingOlder {
		return
	}
	n := len(c.messages) - openMessagesKeep
	for _, m := range c.messages[:n] {
		delete(c.selectables, m.ID)
		delete(c.richStates, m.ID)
		delete(c.revealed, m.ID)
	}
	maps.DeleteFunc(c.msgClicks, func(k msgClickKey, _ *widget.Clickable) bool { return k.id < c.messages[n].ID })
	clear(c.textStates) // keyed by text; made again for the messages shown
	c.messages = slices.Clone(c.messages[n:])
	c.noOlder = false
	c.messageList.Position.First = max(c.messageList.Position.First-n, 0)
}

// notifies is whether a new message from someone else plays the sound and
// flashes the window, in the order Discord's client decides it: never for a
// message sent @silent, while the user is Do Not Disturb, from someone the
// user blocked, or in a message request; a direct message notifies unless the
// conversation is muted (a timed mute that ended no longer counts), and a
// server message when it mentions the user.
func (c *chatView) notifies(m *discord.Message) bool {
	if m.Flags&discord.SuppressNotifications != 0 {
		return false
	}
	if c.status(discord.NullGuildID, c.me.ID) == discord.DoNotDisturbStatus {
		return false
	}
	if c.relationship(m.Author.ID) == discord.BlockedRelationship {
		return false
	}
	if m.GuildID.IsValid() {
		return m.Author.ID != c.me.ID && c.guildNotifies(m)
	}
	for _, r := range c.friends.requests {
		if r.ID == m.ChannelID {
			return false
		}
	}
	if c.st.MutedState != nil && c.st.MutedState.Channel(m.ChannelID) {
		return false
	}
	return true
}

// guildNotifies is whether a server message notifies, as in Discord's client:
// the level is the channel's, else its category's, else the server's; a mute
// of any of them (while it lasts) leaves only mentions; "nothing" is nothing.
func (c *chatView) guildNotifies(m *discord.Message) bool {
	ms := c.st.MutedState
	if ms == nil {
		return c.st.MessageMentions(m) != 0
	}
	g := ms.GuildSettings(m.GuildID)
	chain := []discord.ChannelID{m.ChannelID}
	if ch, err := c.st.Cabinet.Channel(m.ChannelID); err == nil && ch.ParentID.IsValid() {
		chain = append(chain, ch.ParentID)
		if p, err := c.st.Cabinet.Channel(ch.ParentID); err == nil && p.ParentID.IsValid() {
			chain = append(chain, p.ParentID) // a thread's channel's category
		}
	}
	level := g.Notifications
	muted := ms.Guild(m.GuildID, false)
	found := false
	for _, id := range chain {
		muted = muted || ms.Channel(id)
		if found {
			continue
		}
		for _, o := range g.ChannelOverrides {
			if o.ChannelID == id && o.Notifications != gateway.GuildDefaults {
				level, found = o.Notifications, true
				break
			}
		}
	}
	switch {
	case level == gateway.NoNotifications:
		return false
	case level == gateway.AllNotifications && !muted:
		return true
	}
	return c.mentionsMeIn(m, g)
}

// mentionsMeIn is whether a message mentions the user in its server: by name, by @everyone
// or @here, or by one of their roles, unless the server's settings suppress
// those.
func (c *chatView) mentionsMeIn(m *discord.Message, g gateway.UserGuildSetting) bool {
	for _, u := range m.Mentions {
		if u.ID == c.me.ID {
			return true
		}
	}
	if m.MentionEveryone && !g.SuppressEveryone {
		return true
	}
	if g.SuppressRoles || len(m.MentionRoleIDs) == 0 {
		return false
	}
	me, err := c.st.Cabinet.Member(m.GuildID, c.me.ID)
	if err != nil {
		return false
	}
	for _, r := range m.MentionRoleIDs {
		if slices.Contains(me.RoleIDs, r) {
			return true
		}
	}
	return false
}

// markUnread marks the channel unread from message m on, as Discord's
// "Mark Unread" does: read up to the one before it, by hand.
func (c *chatView) markUnread(m discord.Message) {
	if c.selChannel == nil {
		return
	}
	chID, prev := c.selChannel.ID, discord.MessageID(m.ID-1)
	c.heldUnread, c.unreadFrom = chID, prev
	if c.demo {
		return
	}
	cl := c.st.Client
	go func() {
		err := cl.FastRequest("POST", api.EndpointChannels+chID.String()+"/messages/"+prev.String()+"/ack",
			httputil.WithJSONBody(map[string]any{"manual": true, "mention_count": 0}))
		if err != nil {
			c.u.post(func() { c.sendErr = tr("Could not mark the message unread: ") + err.Error() })
		}
	}()
}

// textChannelIcon is the icon of a channel to write in, as Discord's list
// has it: the server's rules channel a book, an announcement channel a
// megaphone, the rest a hash, locked when private.
func (c *chatView) textChannelIcon(ch discord.Channel) *svgIcon {
	locked := privateChannel(ch) || c.hiddenChannel(ch)
	if g, ok := c.guildView(ch.GuildID); ok && g.RulesChannelID == ch.ID {
		return dcIconRules
	}
	if ch.Type == discord.GuildAnnouncement {
		if locked {
			return dcIconAnnouncementsLocked
		}
		return dcIconAnnouncements
	}
	if locked {
		return dcIconTextLocked
	}
	return dcIconText
}
