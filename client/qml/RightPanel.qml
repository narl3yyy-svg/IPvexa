import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import QtCore
import Ipvexa

// Right panel (Nx-style): Notifications (camera status changes as they happen),
// Events (motion and bookmarks from the server, with thumbnails) and Health.
Rectangle {
    id: root
    color: Theme.panel
    property int tab: 0
    property var events: []          // newest first: {time, cam, name, kind, detail}
    property var lastState: ({})     // cam id -> {state, recording}
    property int unread: 0

    signal cameraFocusRequested(int cameraId, real time)
    signal clipPicked(real time)

    // ---- Motion tab: every motion clip in the part of the timeline on screen ----
    property int clipCamera: 0           // the timeline's camera
    property real clipFrom: 0            // the timeline's visible range
    property real clipTo: 0
    property var clipSource: []          // the timeline's events (motion + bookmarks around the view)
    property real playhead: 0
    property string clipKind: "all"      // all | person | vehicle
    property var clips: []
    readonly property bool clipsTooWide: clipTo - clipFrom > 3 * 86400000   // the timeline skips motion then
    function isVehicle(objects) {
        var o = (objects || "").split(","), v = ["car", "truck", "bus", "motorcycle", "bicycle", "train", "boat"]
        for (var i = 0; i < o.length; i++) if (v.indexOf(o[i]) >= 0) return true
        return false
    }
    // Rebuilt only when the set of clips changes, so the list keeps its scroll position.
    function refreshClips() {
        var kind = clipKind, from = clipFrom, to = clipTo
        var list = (clipSource || []).filter(function (e) {
            if (e.kind !== "motion" || e.start < from || e.start >= to) return false
            if (kind === "person") return (e.objects || "").split(",").indexOf("person") >= 0
            if (kind === "vehicle") return root.isVehicle(e.objects)
            return true
        }).sort(function (a, b) { return a.start - b.start })
        var sig = list.map(function (e) { return e.id + ":" + e.end }).join(",")
        if (sig !== clipSig) { clipSig = sig; clips = list }
    }
    property string clipSig: ""
    Timer { id: clipDebounce; interval: 250; onTriggered: root.refreshClips() }
    onClipSourceChanged: clipDebounce.restart()
    onClipFromChanged: clipDebounce.restart()
    onClipToChanged: clipDebounce.restart()
    onClipKindChanged: refreshClips()
    onClipCameraChanged: { clipSig = ""; clips = [] }
    // The clip the playhead is in (motion events are short; one still open counts until now).
    readonly property int currentClip: {
        for (var i = 0; i < clips.length; i++) {
            var e = clips[i], end = e.end > 0 ? e.end : Date.now()
            if (playhead >= e.start - 2000 && playhead <= end) return i
        }
        return -1
    }
    function fmtRange(a, b) {
        var da = new Date(a), db = new Date(b)
        if (da.toDateString() === db.toDateString())
            return da.toLocaleString(Qt.locale(), "ddd d MMM  HH:mm") + " – " + db.toLocaleString(Qt.locale(), "HH:mm")
        return da.toLocaleString(Qt.locale(), "d MMM HH:mm") + " – " + db.toLocaleString(Qt.locale(), "d MMM HH:mm")
    }

    // ---- Events tab data ----
    property var serverEvents: []
    property string eventKind: ""   // "" | motion | bookmark
    function loadEvents() {
        if (!Api.canPlayback) { serverEvents = []; return }
        var q = "/api/events?newest=1&limit=150&from=" + (Date.now() - 7 * 86400000) + (eventKind ? "&kind=" + eventKind : "")
        Api.call("GET", q, null, function (err, list) { if (!err) root.serverEvents = list || [] })
    }
    onEventKindChanged: loadEvents()

    // Cleared motion events: hidden from this list on this computer only. The
    // recordings and the timeline's motion marks stay. Bookmarks are never hidden
    // (they have "Delete bookmark").
    Settings {
        id: cleared
        category: "events"
        property real before: 0      // motion events that started before this are cleared
        property string ids: "[]"    // and these single ones (newer than "before")
    }
    property var clearedIds: {
        try { var a = JSON.parse(cleared.ids); return Array.isArray(a) ? a : [] } catch (e) { return [] }
    }
    readonly property var shownEvents: serverEvents.filter(function (e) {
        return e.kind === "bookmark" || (e.start >= cleared.before && clearedIds.indexOf(e.id) < 0)
    })
    readonly property int clearableEvents: shownEvents.filter(function (e) { return e.kind !== "bookmark" }).length
    function clearEvent(id) {
        var a = clearedIds.concat([id])
        if (a.length > 1000) a = a.slice(a.length - 1000)
        cleared.ids = JSON.stringify(a)
    }
    function clearAllEvents() {
        cleared.before = Date.now()
        cleared.ids = "[]"
    }
    // Alerts live in this app only, so clearing removes them.
    function clearAlert(i) {
        var list = events.slice()
        list.splice(i, 1)
        events = list
    }
    function clearAllAlerts() { events = []; unread = 0 }
    Timer { interval: 10000; repeat: true; running: root.visible && root.tab === 1; triggeredOnStart: true; onTriggered: root.loadEvents() }
    // What a motion event was about, from the objects the server's AI saw.
    function eventBadge(objects) {
        var o = (objects || "").split(",")
        if (o.indexOf("person") >= 0) return "PERSON"
        var vehicles = ["car", "truck", "bus", "motorcycle", "bicycle", "train", "boat"]
        for (var i = 0; i < o.length; i++) if (vehicles.indexOf(o[i]) >= 0) return "VEHICLE"
        return o[0] !== "" ? "ANIMAL" : "MOTION"
    }
    function fmtLen(ms) {
        if (ms <= 0) return "now"
        var s = Math.round(ms / 1000)
        return s < 60 ? s + " s" : Math.floor(s / 60) + " min " + (s % 60) + " s"
    }

    function push(ev) {
        var list = [ev].concat(events)
        if (list.length > 200) list = list.slice(0, 200)
        events = list
        if (tab !== 0 || !visible) unread++
    }

    // Derive events from the camera status the app already polls every 2 s.
    Connections {
        target: Api
        function onCamerasChanged() {
            var seen = root.lastState, next = {}
            var now = Date.now()
            Api.cameras.forEach(function (c) {
                var m = c.status && c.status.main ? c.status.main : {}
                var st = Theme.cameraState(c)
                var cur = { state: st === "starting" ? (seen[c.id] ? seen[c.id].state : "starting") : st, recording: !!m.recording }
                next[c.id] = cur
                var prev = seen[c.id]
                if (!prev) return
                if (prev.state !== cur.state && (cur.state === "offline" || (cur.state === "online" && prev.state === "offline")))
                    root.push({ time: now, cam: c.id, name: c.name, kind: cur.state,
                                detail: cur.state === "offline" ? (m.last_error || "Stream lost") : "Stream restored" })
                if (prev.recording !== cur.recording && cur.state === "online")
                    root.push({ time: now, cam: c.id, name: c.name, kind: cur.recording ? "rec-on" : "rec-off",
                                detail: cur.recording ? "Recording started" : "Recording stopped" })
            })
            root.lastState = next
        }
    }

    function fmtBytes(b) {
        if (!b) return "0 B"
        var u = ["B", "KB", "MB", "GB", "TB"], i = 0
        while (b >= 1024 && i < u.length - 1) { b /= 1024; i++ }
        return b.toFixed(b >= 100 || i === 0 ? 0 : 1) + " " + u[i]
    }
    function fmtDuration(s) {
        var d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60)
        return d > 0 ? d + "d " + h + "h" : h > 0 ? h + "h " + m + "m" : m + "m"
    }

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        // ---- Tabs ----
        Row {
            Layout.fillWidth: true
            Layout.preferredHeight: 38
            Repeater {
                model: [{ t: "Alerts", i: "bell" }, { t: "Events", i: "motion" }, { t: "Motion", i: "play" }, { t: "Health", i: "pulse" }]
                Rectangle {
                    width: root.width / 4
                    height: 38
                    color: tma.containsMouse && root.tab !== index ? Theme.panelAlt : "transparent"
                    Row {
                        anchors.centerIn: parent
                        spacing: 6
                        TileIcon { kind: modelData.i; width: 13; height: 13; color: root.tab === index ? Theme.accent : Theme.textDim; anchors.verticalCenter: parent.verticalCenter }
                        Text { text: modelData.t; color: root.tab === index ? Theme.text : Theme.textDim; font.pixelSize: 12; font.weight: Font.DemiBold; anchors.verticalCenter: parent.verticalCenter }
                        Rectangle {
                            visible: index === 0 && root.unread > 0
                            anchors.verticalCenter: parent.verticalCenter
                            width: Math.max(16, unreadText.implicitWidth + 8); height: 16; radius: 8
                            color: Theme.live
                            Text { id: unreadText; anchors.centerIn: parent; text: root.unread > 99 ? "99+" : root.unread; color: "white"; font.pixelSize: 9; font.weight: Font.Bold }
                        }
                    }
                    Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 2; color: root.tab === index ? Theme.accent : "transparent" }
                    MouseArea { id: tma; anchors.fill: parent; hoverEnabled: true; onClicked: { root.tab = index; if (index === 0) root.unread = 0 } }
                }
            }
        }
        Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Theme.border }

        // ---- Notifications ----
        RowLayout {
            visible: root.tab === 0 && root.events.length > 0
            Layout.fillWidth: true
            Layout.leftMargin: 12
            Layout.rightMargin: 6
            Layout.topMargin: 4
            Layout.bottomMargin: 2
            Text {
                Layout.fillWidth: true
                text: root.events.length + (root.events.length === 1 ? " alert" : " alerts")
                color: Theme.textFaint; font.pixelSize: 11
            }
            IconButton {
                text: "Clear all"; iconKind: "close"; iconSize: 9; size: 24
                tip: "Remove every alert from this list (right-click one to remove just that one)"
                onClicked: root.clearAllAlerts()
            }
        }
        ListView {
            visible: root.tab === 0
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            model: root.events
            spacing: 1
            ScrollBar.vertical: ScrollBar {}
            delegate: Rectangle {
                required property var modelData
                required property int index
                width: ListView.view.width
                height: 54
                color: ema.containsMouse ? Theme.panelAlt : "transparent"
                Rectangle {
                    width: 3; height: parent.height - 12; anchors.verticalCenter: parent.verticalCenter; x: 6; radius: 1.5
                    color: modelData.kind === "offline" ? Theme.live : modelData.kind === "online" ? Theme.online
                         : modelData.kind === "rec-on" ? Theme.warn : Theme.textFaint
                }
                Column {
                    anchors.left: parent.left; anchors.leftMargin: 18
                    anchors.right: parent.right; anchors.rightMargin: 10
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 2
                    RowLayout {
                        width: parent.width
                        Text { Layout.fillWidth: true; text: modelData.name; color: Theme.text; font.pixelSize: 12; font.weight: Font.DemiBold; elide: Text.ElideRight }
                        Text { text: new Date(modelData.time).toLocaleTimeString(Qt.locale(), "HH:mm:ss"); color: Theme.textFaint; font.pixelSize: 10 }
                    }
                    Text {
                        width: parent.width
                        text: modelData.kind === "offline" ? "Camera offline" : modelData.kind === "online" ? "Camera back online" : modelData.detail
                        color: modelData.kind === "offline" ? "#ff8a93" : Theme.textDim
                        font.pixelSize: 11
                    }
                    Text {
                        visible: modelData.kind === "offline" && modelData.detail !== ""
                        width: parent.width
                        text: modelData.detail
                        color: Theme.textFaint
                        font.pixelSize: 10
                        elide: Text.ElideRight
                    }
                }
                MouseArea {
                    id: ema
                    anchors.fill: parent
                    hoverEnabled: true
                    acceptedButtons: Qt.LeftButton | Qt.RightButton
                    onClicked: (m) => {
                        if (m.button === Qt.RightButton) { alertMenu.popup(); return }
                        root.cameraFocusRequested(modelData.cam, modelData.time)
                    }
                    ToolTip.visible: containsMouse && !alertMenu.visible
                    ToolTip.delay: 700
                    ToolTip.text: "Show this camera at " + new Date(modelData.time).toLocaleTimeString(Qt.locale(), "HH:mm:ss") + " (right-click to clear)"
                }
                Menu {
                    id: alertMenu
                    MenuItem { text: "Show this camera"; onTriggered: root.cameraFocusRequested(modelData.cam, modelData.time) }
                    MenuSeparator {}
                    MenuItem { text: "Clear"; onTriggered: root.clearAlert(index) }
                    MenuItem { text: "Clear all alerts"; onTriggered: root.clearAllAlerts() }
                }
            }
            Column {
                anchors.centerIn: parent
                visible: root.events.length === 0
                spacing: 8
                TileIcon { anchors.horizontalCenter: parent.horizontalCenter; kind: "bell"; width: 30; height: 30; color: Theme.textFaint }
                Text { anchors.horizontalCenter: parent.horizontalCenter; text: "No notifications"; color: Theme.textDim; font.pixelSize: 13 }
                Text { anchors.horizontalCenter: parent.horizontalCenter; width: root.width - 40; horizontalAlignment: Text.AlignHCenter; wrapMode: Text.Wrap
                       text: "Cameras going offline or coming back, and recording starting or stopping, appear here while the app is open."
                       color: Theme.textFaint; font.pixelSize: 11 }
            }
        }

        // ---- Events (server) ----
        ColumnLayout {
            visible: root.tab === 1
            Layout.fillWidth: true
            Layout.fillHeight: true
            spacing: 0
            RowLayout {
                Layout.fillWidth: true
                Layout.margins: 8
                Layout.rightMargin: 6
                spacing: 4
                Segmented {
                    value: root.eventKind === "" ? "all" : root.eventKind
                    options: [{ value: "all", label: "All" }, { value: "motion", label: "Motion" }, { value: "bookmark", label: "Bookmarks" }]
                    onPicked: (v) => root.eventKind = v === "all" ? "" : v
                }
                Item { Layout.fillWidth: true }
                IconButton {
                    text: "Clear all"; iconKind: "close"; iconSize: 9; size: 24
                    enabled: root.clearableEvents > 0
                    tip: "Clear every motion event from this list (right-click one to clear just that one). The recordings and the timeline's motion marks stay; bookmarks stay too."
                    onClicked: root.clearAllEvents()
                }
            }
            ListView {
                id: evList
                Layout.fillWidth: true
                Layout.fillHeight: true
                clip: true
                spacing: 1
                model: root.shownEvents
                ScrollBar.vertical: ScrollBar {}
                delegate: Rectangle {
                    required property var modelData
                    readonly property var cam: Theme.findCamera(Api.cameras, modelData.camera_id)
                    readonly property bool isBm: modelData.kind === "bookmark"
                    width: ListView.view.width
                    height: 64
                    color: evMa.containsMouse ? Theme.panelAlt : "transparent"
                    Rectangle {
                        id: thumbBox
                        x: 8; anchors.verticalCenter: parent.verticalCenter
                        width: 88; height: 50; radius: 4
                        color: "#0b0e10"
                        clip: true
                        Image {
                            id: thumb
                            anchors.fill: parent
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                            sourceSize.width: 176
                            // Only request thumbnails for rows on screen.
                            property int retry: 0
                            source: evList.visible ? Api.eventThumbUrl(modelData.id) + "&w=176" + (retry > 0 ? "&r=" + retry : "") : ""
                            // A brand-new event's snapshot may still be on its way: try again shortly.
                            Timer {
                                interval: 3000
                                running: thumb.status === Image.Error && thumb.retry < 3 && Date.now() - modelData.start < 120000
                                onTriggered: thumb.retry++
                            }
                        }
                        TileIcon {
                            anchors.centerIn: parent
                            visible: thumb.status !== Image.Ready
                            kind: isBm ? "bookmark" : "motion"
                            width: 16; height: 16
                            color: Theme.textFaint
                        }
                        Rectangle {
                            anchors.left: parent.left; anchors.bottom: parent.bottom; anchors.margins: 3
                            width: kindText.implicitWidth + 8; height: 14; radius: 3
                            color: isBm ? "#c0f5a524" : "#c0e5484d"
                            Text { id: kindText; anchors.centerIn: parent; text: isBm ? "BOOKMARK" : root.eventBadge(modelData.objects); color: "white"; font.pixelSize: 8; font.weight: Font.Bold }
                        }
                    }
                    Column {
                        anchors.left: thumbBox.right; anchors.leftMargin: 10
                        anchors.right: parent.right; anchors.rightMargin: 10
                        anchors.verticalCenter: parent.verticalCenter
                        spacing: 2
                        Text { width: parent.width; text: cam ? cam.name : "Camera " + modelData.camera_id; color: Theme.text; font.pixelSize: 12; font.weight: Font.DemiBold; elide: Text.ElideRight }
                        Text {
                            width: parent.width
                            text: new Date(modelData.start).toLocaleString(Qt.locale(), "ddd d MMM  HH:mm:ss")
                            color: Theme.textDim; font.pixelSize: 11
                        }
                        Text {
                            width: parent.width
                            text: isBm ? (modelData.note || "(no note)") + (modelData.author ? "  ·  " + modelData.author : "")
                                       : root.fmtLen(modelData.end > 0 ? modelData.end - modelData.start : 0)
                                         + (modelData.objects ? "  ·  " + modelData.objects.split(",").join(", ") : "")
                            color: Theme.textFaint; font.pixelSize: 10
                            elide: Text.ElideRight
                        }
                    }
                    MouseArea {
                        id: evMa
                        anchors.fill: parent
                        hoverEnabled: true
                        acceptedButtons: Qt.LeftButton | Qt.RightButton
                        onClicked: (m) => {
                            if (m.button === Qt.RightButton) { evMenu.popup(); return }
                            root.cameraFocusRequested(modelData.camera_id, modelData.start + 8000)
                        }
                    }
                    Menu {
                        id: evMenu
                        MenuItem { text: "Play from here"; onTriggered: root.cameraFocusRequested(modelData.camera_id, modelData.start + 8000) }
                        MenuSeparator { visible: !isBm; height: visible ? implicitHeight : 0 }
                        MenuItem {
                            text: "Clear"
                            visible: !isBm
                            height: visible ? implicitHeight : 0
                            onTriggered: root.clearEvent(modelData.id)
                        }
                        MenuItem {
                            text: "Clear all motion events"
                            visible: !isBm
                            height: visible ? implicitHeight : 0
                            onTriggered: root.clearAllEvents()
                        }
                        MenuItem {
                            text: "Delete bookmark"
                            visible: isBm && (Api.isAdmin || modelData.author === Api.username)
                            height: visible ? implicitHeight : 0
                            onTriggered: Api.call("DELETE", "/api/events/" + modelData.id, null, function () { root.loadEvents() })
                        }
                    }
                }
                Column {
                    anchors.centerIn: parent
                    visible: evList.count === 0
                    spacing: 8
                    width: root.width - 40
                    TileIcon { anchors.horizontalCenter: parent.horizontalCenter; kind: "motion"; width: 30; height: 30; color: Theme.textFaint }
                    Text { anchors.horizontalCenter: parent.horizontalCenter; text: !Api.canPlayback ? "Your account can't view recordings" : root.serverEvents.length > 0 ? "All events cleared" : "No events this week"; color: Theme.textDim; font.pixelSize: 13 }
                    Text {
                        width: parent.width; horizontalAlignment: Text.AlignHCenter; wrapMode: Text.Wrap
                        visible: Api.canPlayback && root.serverEvents.length === 0
                        text: "Turn on motion detection in a camera's settings (Motion tab), or right-click the timeline to add a bookmark."
                        color: Theme.textFaint; font.pixelSize: 11
                    }
                }
            }
        }

        // ---- Motion clips in the timeline's view ----
        ColumnLayout {
            visible: root.tab === 2
            Layout.fillWidth: true
            Layout.fillHeight: true
            spacing: 0
            RowLayout {
                Layout.fillWidth: true
                Layout.margins: 8
                Layout.bottomMargin: 2
                spacing: 4
                Segmented {
                    value: root.clipKind
                    options: [{ value: "all", label: "All" }, { value: "person", label: "People" }, { value: "vehicle", label: "Vehicles" }]
                    onPicked: (v) => root.clipKind = v
                }
            }
            Text {
                Layout.fillWidth: true
                Layout.leftMargin: 12
                Layout.rightMargin: 8
                Layout.bottomMargin: 6
                visible: root.clipCamera > 0 && Api.canPlayback
                text: (root.clipsTooWide ? "" : root.clips.length + (root.clips.length === 1 ? " clip" : " clips") + "  ·  ")
                      + root.fmtRange(root.clipFrom, root.clipTo)
                color: Theme.textFaint; font.pixelSize: 11
                elide: Text.ElideRight
            }
            ListView {
                id: clipList
                Layout.fillWidth: true
                Layout.fillHeight: true
                clip: true
                spacing: 1
                model: root.clipsTooWide ? [] : root.clips
                ScrollBar.vertical: ScrollBar {}
                // Keep the clip being played in sight.
                Connections {
                    target: root
                    function onCurrentClipChanged() {
                        if (root.currentClip >= 0 && !clipHover.hovered) clipList.positionViewAtIndex(root.currentClip, ListView.Contain)
                    }
                }
                HoverHandler { id: clipHover }
                delegate: Rectangle {
                    id: clipRow
                    required property var modelData
                    required property int index
                    readonly property bool cur: index === root.currentClip
                    width: ListView.view.width
                    height: 60
                    color: cur ? Theme.accentSoft : rowMa.containsMouse ? Theme.panelAlt : "transparent"
                    Rectangle { visible: clipRow.cur; width: 3; height: parent.height; color: Theme.accent }
                    Rectangle {
                        id: clipThumb
                        x: 10; anchors.verticalCenter: parent.verticalCenter
                        width: 80; height: 45; radius: 4
                        color: "#0b0e10"
                        clip: true
                        Image {
                            id: cimg
                            anchors.fill: parent
                            fillMode: Image.PreserveAspectCrop
                            asynchronous: true
                            sourceSize.width: 160
                            source: clipList.visible ? Api.eventThumbUrl(clipRow.modelData.id) + "&w=160" : ""
                        }
                        TileIcon { anchors.centerIn: parent; visible: cimg.status !== Image.Ready; kind: "motion"; width: 14; height: 14; color: Theme.textFaint }
                        Rectangle {
                            anchors.left: parent.left; anchors.bottom: parent.bottom; anchors.margins: 3
                            width: badge.implicitWidth + 8; height: 13; radius: 3
                            color: "#c0e5484d"
                            Text { id: badge; anchors.centerIn: parent; text: root.eventBadge(clipRow.modelData.objects); color: "white"; font.pixelSize: 8; font.weight: Font.Bold }
                        }
                    }
                    Column {
                        anchors.left: clipThumb.right; anchors.leftMargin: 10
                        anchors.right: parent.right; anchors.rightMargin: 10
                        anchors.verticalCenter: parent.verticalCenter
                        spacing: 2
                        Text {
                            width: parent.width
                            text: new Date(clipRow.modelData.start).toLocaleString(Qt.locale(), root.clipTo - root.clipFrom > 86400000 ? "ddd d MMM  HH:mm:ss" : "HH:mm:ss")
                                  + "   " + root.fmtLen(clipRow.modelData.end > 0 ? clipRow.modelData.end - clipRow.modelData.start : 0)
                            color: clipRow.cur ? Theme.accent : Theme.text
                            font.pixelSize: 12; font.weight: Font.DemiBold
                        }
                        Text {
                            width: parent.width
                            text: (clipRow.modelData.objects ? clipRow.modelData.objects.split(",").join(", ") : "Motion") + (clipRow.cur ? "  ·  playing" : "")
                            color: Theme.textDim; font.pixelSize: 11
                            elide: Text.ElideRight
                        }
                    }
                    MouseArea {
                        id: rowMa
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: root.clipPicked(clipRow.modelData.start - 2000)
                    }
                }
                Column {
                    anchors.centerIn: parent
                    visible: clipList.count === 0
                    spacing: 8
                    width: root.width - 40
                    TileIcon { anchors.horizontalCenter: parent.horizontalCenter; kind: "motion"; width: 30; height: 30; color: Theme.textFaint }
                    Text {
                        width: parent.width; horizontalAlignment: Text.AlignHCenter; wrapMode: Text.Wrap
                        text: !Api.canPlayback ? "Your account can't view recordings"
                            : root.clipCamera <= 0 ? "Select a camera"
                            : root.clipsTooWide ? "Zoom the timeline in to 3 days or less to list motion clips"
                            : root.clipKind === "person" ? "No people in this part of the timeline"
                            : root.clipKind === "vehicle" ? "No vehicles in this part of the timeline"
                            : "No motion in this part of the timeline"
                        color: Theme.textDim; font.pixelSize: 13
                    }
                    Text {
                        width: parent.width; horizontalAlignment: Text.AlignHCenter; wrapMode: Text.Wrap
                        visible: Api.canPlayback && root.clipCamera > 0 && !root.clipsTooWide
                        text: "The list follows the timeline: zoom out or drag it to see more."
                        color: Theme.textFaint; font.pixelSize: 11
                    }
                }
            }
        }

        // ---- Health ----
        Flickable {
            visible: root.tab === 3
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            contentHeight: healthCol.implicitHeight + 16
            ScrollBar.vertical: ScrollBar {}
            Column {
                id: healthCol
                width: parent.width
                padding: 12
                spacing: 10

                // Storage
                Column {
                    width: healthCol.width - 24
                    spacing: 6
                    property var d: Api.system.disk
                    Text { text: "STORAGE"; color: Theme.textFaint; font.pixelSize: 10; font.weight: Font.Bold; font.letterSpacing: 1 }
                    Rectangle {
                        width: parent.width; height: 8; radius: 4; color: "#12171a"
                        Rectangle {
                            height: parent.height; radius: 4
                            width: parent.d && parent.d.total ? parent.width * (1 - parent.d.free / parent.d.total) : 0
                            color: parent.d && parent.d.total && parent.d.free / parent.d.total < 0.12 ? Theme.live : Theme.accent
                        }
                    }
                    Text {
                        text: parent.d && parent.d.total ? root.fmtBytes(parent.d.total - parent.d.free) + " used of " + root.fmtBytes(parent.d.total)
                                                           + " · " + root.fmtBytes(parent.d.free) + " free" : "—"
                        color: Theme.textDim; font.pixelSize: 11
                    }
                    Text {
                        visible: Api.system.write_bps !== undefined
                        text: "Writing " + ((Api.system.write_bps || 0) * 8 / 1e6).toFixed(1) + " Mb/s  ·  "
                              + root.fmtBytes((Api.system.write_bps || 0) * 86400) + " per day"
                              + (Api.system.write_bps > 0 && parent.d && parent.d.free
                                 ? "  ·  ~" + Math.floor(parent.d.free / (Api.system.write_bps * 86400)) + " days of space left" : "")
                        color: Theme.textFaint; font.pixelSize: 10
                        width: parent.width
                        wrapMode: Text.Wrap
                    }
                    Text {
                        visible: !!Api.system.uptime_s
                        text: "Server " + (Api.system.version || "") + " · up " + root.fmtDuration(Api.system.uptime_s || 0)
                        color: Theme.textFaint; font.pixelSize: 10
                    }
                }
                Rectangle { width: healthCol.width - 24; height: 1; color: Theme.border }
                Text { text: "CAMERAS"; color: Theme.textFaint; font.pixelSize: 10; font.weight: Font.Bold; font.letterSpacing: 1 }

                Repeater {
                    // The list only changes when cameras do; each row follows its camera's
                    // live status (the rows aren't rebuilt on every status poll).
                    model: Api.cameraList
                    Rectangle {
                        required property var modelData
                        readonly property var live: Theme.findCamera(Api.cameras, modelData.id) || modelData
                        readonly property var m: live.status && live.status.main ? live.status.main : null
                        readonly property var rec: (Api.system.recordings || []).filter(function (r) { return r.id === modelData.id })[0]
                        width: healthCol.width - 24
                        height: hc.implicitHeight + 14
                        radius: 6
                        color: "#151b1e"
                        border.color: Theme.border
                        Column {
                            id: hc
                            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top
                            anchors.margins: 8
                            spacing: 3
                            RowLayout {
                                width: parent.width
                                Rectangle { implicitWidth: 7; implicitHeight: 7; radius: 3.5; color: Theme.stateColor(Theme.cameraState(live)) }
                                Text { Layout.fillWidth: true; text: modelData.name; color: Theme.text; font.pixelSize: 12; font.weight: Font.DemiBold; elide: Text.ElideRight }
                                Text { text: Theme.cameraState(live) + (m && m.state === "idle" ? " · HD on demand" : ""); color: Theme.textDim; font.pixelSize: 10 }
                            }
                            Text {
                                text: m && m.width ? (m.codec || "").toUpperCase() + " " + m.width + "×" + m.height + (m.fps ? " @ " + m.fps + " fps" : "")
                                                     + " · " + ((m.bitrate_bps || 0) / 1e6).toFixed(2) + " Mb/s" : "no stream info"
                                color: Theme.textDim; font.pixelSize: 10; font.family: Theme.mono
                            }
                            Text {
                                text: (m && m.recording ? "Recording" : "Not recording")
                                      + (rec ? " · " + root.fmtBytes(rec.bytes) + " stored" : "")
                                      + (m ? " · " + (m.viewers || 0) + " viewers · " + (m.restarts || 0) + " reconnects" : "")
                                color: Theme.textFaint; font.pixelSize: 10
                            }
                            // The camera's clock, as last checked by the server (every 30 min).
                            Text {
                                readonly property var ck: live.clock
                                visible: !!ck
                                width: parent.width
                                elide: Text.ElideRight
                                text: !ck ? "" : ck.error ? "Clock: " + ck.error
                                      : "Clock " + (Math.abs(ck.offset_ms) < 1000 ? "in step" : (ck.offset_ms > 0 ? "+" : "") + (ck.offset_ms / 1000).toFixed(1) + " s")
                                        + (ck.uses_server ? " · time from this server" : ck.ntp_server ? " · NTP " + ck.ntp_server : " · set by hand")
                                        + (ck.corrected_at && Date.now() - ck.corrected_at < 86400000 ? " · corrected " + new Date(ck.corrected_at).toLocaleTimeString(Qt.locale(), "HH:mm") : "")
                                color: ck && (ck.error || Math.abs(ck.offset_ms) >= 2000) ? Theme.warn : Theme.textFaint
                                font.pixelSize: 10
                            }
                            Text {
                                visible: !!(m && Theme.cameraState(live) === "offline" && m.last_error)
                                width: parent.width
                                text: m && m.last_error ? m.last_error : ""
                                color: "#ff8a93"; font.pixelSize: 10; elide: Text.ElideRight
                            }
                        }
                    }
                }
            }
        }
    }
}
