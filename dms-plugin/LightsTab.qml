import QtQuick
import qs.Common
import qs.DCommon.Widgets
import qs.Modules.Plugins
import qs.Modules.DDash
import "lights.js" as Lights

// The dash tab: finds the lights, shows a card for each, and runs owl to change them.
DashTabComponent {
    id: root

    property int rowBudget: DashMetrics.defaultTabRows
    property var devices: []
    property var scenes: ({}) // scene names by kind of light
    property var queues: ({}) // commands not finished yet, by MAC
    property var revisions: ({}) // how many commands were given, by MAC
    property bool searching: false
    property string error: ""

    readonly property bool anyOn: devices.some(device => device.state?.on)
    readonly property bool wide: width >= DashMetrics.gridRowUnit * 6

    focusTarget: refreshButton
    implicitHeight: Math.max(DashMetrics.tabMinHeight, Math.min(DashMetrics.heightForRows(rowBudget), header.height + Theme.spacingM + body.contentHeight))

    // The tab is given its properties one by one after it is created.
    Component.onCompleted: Qt.callLater(refresh)
    onLiveChanged: Qt.callLater(refresh)
    onPluginServiceChanged: Qt.callLater(refresh)

    // Runs owl and calls done with its parsed output, unless the tab is gone by then.
    function owl(args, done) {
        const command = ["sh", "-c", 'exec owl "$@" 2>&1', "owl"].concat(args);
        Proc.runCommand(null, command, (output, exitCode, timedOut) => {
            const result = Lights.parseOutput(output);
            if (exitCode === 127)
                result.error = "The owl command wasn't found. Install it where the shell can find it.";
            else if (timedOut)
                result.error = "owl took too long to answer.";
            result.ok = exitCode === 0;
            done(result);
        }, 0, 30000, root);
    }

    // Looks for lights, which takes a few seconds. Lights found last time are asked directly
    // meanwhile, so they can be used at once.
    function refresh() {
        if (!live || !pluginService || !pluginId || searching)
            return;
        searching = true;
        error = "";
        if (devices.length === 0)
            devices = pluginService.loadPluginState(pluginId, "devices", []);
        if (devices.length > 0)
            readStates(devices.map(device => device.ip));

        const before = revisions;
        owl(["list", "--json", "--timeout", "3s"], result => {
            searching = false;
            if (!result.value) {
                error = result.error;
                return;
            }
            devices = result.value.map(found => keepNewer(found, before));
            if (devices.length === 0)
                error = result.error;
            pluginService.savePluginState(pluginId, "devices", devices.map(device => Object.assign({}, device, {
                    state: undefined
                })));
            loadScenes();
        });
    }

    function readStates(ips) {
        const before = revisions;
        owl(["info", "--json"].concat(ips), result => {
            // Addresses can move to another light, so match by MAC.
            const views = result.value ?? [];
            devices = devices.map(device => {
                const found = views.find(view => view.mac === device.mac);
                return found ? keepNewer(found, before) : device;
            });
            loadScenes();
        });
    }

    // Keeps the state shown for a light that was changed after owl started reading it.
    function keepNewer(found, before) {
        const shown = devices.find(device => device.mac === found.mac);
        const changed = queues[found.mac] || revisions[found.mac] !== before[found.mac];
        return shown && changed ? Object.assign({}, found, {
            state: shown.state
        }) : found;
    }

    function loadScenes() {
        devices.filter(device => device.state && Lights.features(device).scenes).forEach(device => {
            const kind = device.capabilities.class;
            if (scenes[kind])
                return;
            scenes = Object.assign({}, scenes, {
                [kind]: []
            });
            owl(["scenes", "--json", device.ip], result => {
                scenes = Object.assign({}, scenes, {
                    [kind]: result.value ? result.value.map(scene => scene.name) : undefined
                });
            });
        });
    }

    // Shows a change at once and sends it. Each light gets one command at a time, in order.
    function change(mac, command, value) {
        const device = devices.find(device => device.mac === mac);
        if (!device?.state)
            return;
        const idle = !queues[mac];
        error = "";
        devices = Lights.withState(devices, mac, Lights.predict(device.state, command, value));
        revisions = Object.assign({}, revisions, {
            [mac]: (revisions[mac] ?? 0) + 1
        });
        queues = Object.assign({}, queues, {
            [mac]: Lights.enqueue(queues[mac] ?? [], command, value)
        });
        if (idle)
            sendNext(mac);
    }

    function sendNext(mac) {
        const device = devices.find(device => device.mac === mac);
        const [next, ...waiting] = queues[mac];
        if (!next || !device) {
            queues = Object.assign({}, queues, {
                [mac]: undefined
            });
            if (device)
                readStates([device.ip]);
            return;
        }
        queues = Object.assign({}, queues, {
            [mac]: waiting
        });
        const args = next.value === undefined ? [next.command] : [next.command, String(next.value)];
        owl(args.concat([device.ip]), result => {
            if (!result.ok)
                error = result.error;
            sendNext(mac);
        });
    }

    function changeAll(command) {
        devices.forEach(device => change(device.mac, command));
    }

    function restoreFocus() {
        refreshButton.forceActiveFocus(Qt.OtherFocusReason);
    }

    Item {
        id: header
        width: parent.width
        height: Theme.buttonHeightM

        StyledText {
            anchors.left: parent.left
            anchors.leftMargin: Theme.spacingS
            anchors.right: actions.left
            anchors.rightMargin: Theme.spacingM
            anchors.verticalCenter: parent.verticalCenter
            text: root.error || (root.searching ? "Looking for lights…" : root.devices.length === 1 ? "1 light" : root.devices.length + " lights")
            font.pixelSize: Theme.fontSizeMedium
            color: root.error ? Theme.error : Theme.surfaceVariantText
            wrapMode: Text.WordWrap
            maximumLineCount: 2
            elide: Text.ElideRight
        }

        Row {
            id: actions
            anchors.right: parent.right
            anchors.verticalCenter: parent.verticalCenter
            spacing: Theme.spacingS

            DButton {
                anchors.verticalCenter: parent.verticalCenter
                visible: root.devices.length > 1
                text: root.anyOn ? "All off" : "All on"
                reserveText: "All off"
                iconName: "power_settings_new"
                variant: "tonal"
                enabled: root.devices.some(device => device.state)
                onClicked: root.changeAll(root.anyOn ? "off" : "on")
            }

            DActionButton {
                id: refreshButton
                anchors.verticalCenter: parent.verticalCenter
                buttonSize: Theme.buttonHeightS
                iconName: "refresh"
                tooltipText: "Look for lights"
                enabled: !root.searching
                onClicked: root.refresh()
            }
        }
    }

    Column {
        anchors.centerIn: parent
        visible: root.devices.length === 0
        spacing: Theme.spacingS

        DIcon {
            anchors.horizontalCenter: parent.horizontalCenter
            name: root.searching ? "search" : "lightbulb"
            size: Theme.iconSizeLarge
            color: Theme.surfaceVariantText
        }

        StyledText {
            anchors.horizontalCenter: parent.horizontalCenter
            text: root.searching ? "Looking for lights…" : "No lights found"
            font.pixelSize: Theme.fontSizeLarge
            color: Theme.surfaceVariantText
        }
    }

    DFlickable {
        id: body
        anchors.top: header.bottom
        anchors.topMargin: Theme.spacingM
        anchors.bottom: parent.bottom
        width: parent.width
        contentHeight: grid.implicitHeight
        clip: true

        Grid {
            id: grid
            width: parent.width
            columns: root.wide && root.devices.length > 1 ? 2 : 1
            spacing: DashMetrics.gridGap

            // Counting the lights, rather than using them as the model, keeps the cards (and a
            // slider being dragged) when a light's state changes.
            Repeater {
                model: root.devices.length

                LightCard {
                    required property int index

                    width: (grid.width - grid.spacing * (grid.columns - 1)) / grid.columns
                    device: root.devices[index] ?? null
                    scenes: root.scenes[device?.capabilities?.class] ?? []
                    surfaceTracker: root.transientSurfaceTracker
                    onChanged: (command, value) => root.change(device.mac, command, value)
                }
            }
        }
    }
}
