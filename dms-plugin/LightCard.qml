import QtQuick
import qs.Common
import qs.DCommon.Widgets
import qs.Modules.DDash.Overview
import "lights.js" as Lights

// One light's controls. Asks for changes through the changed signal, in owl's terms.
Card {
    id: root

    property var device: null
    property var scenes: []
    property var surfaceTracker: null

    readonly property var light: device?.state ?? null
    readonly property var can: Lights.features(device ?? {})
    readonly property bool isOn: light?.on === true

    signal changed(string command, var value)

    implicitHeight: controls.implicitHeight + pad * 2
    enabled: light !== null

    // A slider that follows the light, except while being dragged.
    component Control: Row {
        id: control

        property string icon: ""
        property string label: ""
        property alias unit: slider.unit
        property alias minimum: slider.minimum
        property alias maximum: slider.maximum
        property alias step: slider.step
        property alias trackGradient: slider.trackGradient
        property int current: 0

        signal picked(int value)

        width: controls.width
        spacing: Theme.spacingM

        DIcon {
            anchors.verticalCenter: parent.verticalCenter
            name: control.icon
            size: Theme.iconSize
            color: root.mutedColor
        }

        DSlider {
            id: slider
            anchors.verticalCenter: parent.verticalCenter
            width: parent.width - Theme.iconSize - control.spacing
            Accessible.name: control.label
            onSliderDragFinished: value => control.picked(value)

            Binding on value {
                value: control.current
                restoreMode: Binding.RestoreNone
                when: !slider.isDragging
            }
        }
    }

    Column {
        id: controls
        width: parent.width
        spacing: Theme.spacingS

        Item {
            width: parent.width
            height: Math.max(names.implicitHeight, power.height)

            DIcon {
                id: icon
                anchors.verticalCenter: parent.verticalCenter
                name: root.device?.capabilities?.class === "socket" ? "power" : "lightbulb"
                size: Theme.iconSize
                color: root.isOn ? root.accentColor : root.mutedColor
            }

            Column {
                id: names
                anchors.left: icon.right
                anchors.leftMargin: Theme.spacingM
                anchors.right: power.left
                anchors.rightMargin: Theme.spacingM
                anchors.verticalCenter: parent.verticalCenter

                StyledText {
                    width: parent.width
                    text: root.device?.name ?? ""
                    font.pixelSize: Theme.fontSizeMedium
                    font.weight: Theme.fontWeightMedium
                    color: root.contentColor
                    elide: Text.ElideRight
                }

                StyledText {
                    width: parent.width
                    text: root.device ? Lights.describe(root.device) : ""
                    font.pixelSize: Theme.fontSizeSmall
                    color: root.mutedColor
                    elide: Text.ElideRight
                }
            }

            DToggle {
                id: power
                anchors.right: parent.right
                anchors.verticalCenter: parent.verticalCenter
                checked: root.isOn
                Accessible.name: root.device?.name ?? ""
                onToggled: checked => root.changed(checked ? "on" : "off", undefined)
            }
        }

        Control {
            visible: root.can.brightness
            icon: "brightness_6"
            label: "Brightness"
            unit: "%"
            minimum: root.can.minDimming
            maximum: 100
            current: root.light?.dimming ?? 100
            onPicked: value => root.changed("brightness", value)
        }

        Control {
            visible: root.can.temp
            icon: "thermostat"
            label: "Colour temperature"
            unit: " K"
            minimum: root.can.kelvin.min
            maximum: root.can.kelvin.max
            step: 100
            current: root.light?.temp ?? Math.round((minimum + maximum) / 2)
            trackGradient: Gradient {
                orientation: Gradient.Horizontal
                GradientStop { position: 0; color: "#ffb469" }
                GradientStop { position: 0.5; color: "#fff1e0" }
                GradientStop { position: 1; color: "#cfe0ff" }
            }
            onPicked: value => root.changed("temp", value)
        }

        Control {
            visible: root.can.color
            icon: "palette"
            label: "Colour"
            unit: "°"
            minimum: 0
            maximum: 359
            current: root.light?.color?.hue ?? 0
            trackGradient: Gradient {
                orientation: Gradient.Horizontal
                GradientStop { position: 0; color: "#ff0000" }
                GradientStop { position: 0.167; color: "#ffff00" }
                GradientStop { position: 0.333; color: "#00ff00" }
                GradientStop { position: 0.5; color: "#00ffff" }
                GradientStop { position: 0.667; color: "#0000ff" }
                GradientStop { position: 0.833; color: "#ff00ff" }
                GradientStop { position: 1; color: "#ff0000" }
            }
            onPicked: value => root.changed("color", value + ",100")
        }

        DDropdown {
            id: sceneMenu
            visible: root.scenes.length > 0
            width: parent.width
            compactMode: true
            enableFuzzySearch: true
            emptyText: "Scene"
            options: root.scenes
            transientSurfaceTracker: root.surfaceTracker
            Accessible.name: "Scene"
            onValueChanged: value => root.changed("scene", value)

            Binding on currentValue {
                value: root.light?.scene ?? ""
                restoreMode: Binding.RestoreNone
            }
        }
    }
}
