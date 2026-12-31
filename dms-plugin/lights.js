.pragma library

// Pure functions over the devices in owl's JSON output. None of them modify their arguments.

// Used when a light doesn't report its own range. Every tunable WiZ light covers it.
const defaultKelvin = { min: 2200, max: 6500 };

// Splits owl's combined output into JSON and error messages, which it prefixes with "owl: ".
function parseOutput(output) {
    const lines = output.split("\n");
    const errors = lines.filter(line => line.startsWith("owl: ")).map(line => line.slice(5));
    const rest = lines.filter(line => !line.startsWith("owl: ")).join("\n");
    try {
        return { value: JSON.parse(rest), error: errors.join("\n") };
    } catch (e) {
        return { value: null, error: errors.join("\n") || rest.trim() };
    }
}

// What a device can do, assuming the least for one that couldn't be identified.
function features(device) {
    const caps = device.capabilities;
    const kind = caps?.class ?? "";
    return {
        brightness: kind !== "" && kind !== "socket",
        temp: ["rgb", "tunable-white", "fan-tunable-white"].includes(kind),
        color: kind === "rgb",
        scenes: caps?.effects === true,
        minDimming: caps?.minDimming ?? 10,
        kelvin: caps?.kelvin ?? defaultKelvin
    };
}

function describe(device) {
    const state = device.state;
    if (!state)
        return "Not responding";
    if (!state.on)
        return "Off";
    const mode = state.scene ? state.scene : state.color ? "Colour" : state.temp ? state.temp + " K" : "";
    return ["On", state.dimming ? state.dimming + "%" : "", mode].filter(part => part).join(" · ");
}

// The state a light should have after "owl COMMAND VALUE", shown until it reports its own.
function predict(state, command, value) {
    const modeless = { on: true, dimming: state?.dimming };
    switch (command) {
    case "on":
    case "off":
        return Object.assign({}, state, { on: command === "on" });
    case "brightness":
        return Object.assign({}, state, { on: true, dimming: Number(value) });
    case "temp":
        return Object.assign(modeless, { temp: Number(value) });
    case "color": {
        const [hue, saturation] = value.split(",").map(Number);
        return Object.assign(modeless, { color: { hue: hue, saturation: saturation } });
    }
    case "scene":
        return Object.assign(modeless, { scene: value });
    }
    return state;
}

function withState(devices, mac, state) {
    return devices.map(device => device.mac === mac ? Object.assign({}, device, { state: state }) : device);
}

// Commands of the same group replace each other, so only the last one waiting needs to run.
function group(command) {
    if (command === "on" || command === "off")
        return "power";
    return command === "brightness" ? command : "mode";
}

// Adds a command to the ones waiting to be sent to a light, dropping any it makes pointless.
function enqueue(waiting, command, value) {
    const kept = command === "off" ? [] : waiting.filter(other => group(other.command) !== group(command));
    return kept.concat([{ command: command, value: value }]);
}
