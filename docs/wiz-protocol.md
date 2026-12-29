# WiZ local protocol reference

WiZ devices are controlled entirely over the LAN with JSON over UDP on port 38899; there is no cloud or pairing step. This reference follows OpenWiZLight's `wiz/` package, which mirrors pywizlight.

## Transport

Every request is one UTF-8 JSON datagram sent to `<device-ip>:38899`. The reply comes back to the sender's source port, so an ephemeral socket works for requests.

```json
{"method": "getPilot", "params": {}}
```

A successful reply echoes `method` and carries data in `result`. A failed one carries `error` instead:

```json
{"method": "getPilot", "env": "pro", "result": {"mac": "a8bb50aabbcc", "state": true, "dimming": 80}}
{"method": "getModelConfig", "env": "pro", "error": {"code": -32601, "message": "Method not found"}}
```

| Error code | Meaning |
| --- | --- |
| -32601 | Method not implemented by this firmware (e.g. `getModelConfig` before 1.22) |
| -32602 | Invalid params; also returned for an unsigned write to firmware that requires signing |
| -32605 | Security error: bad signature, or `sigTs` too far from the device clock |

Retries: UDP drops packets, so resend until a reply whose `method` matches arrives.

- Send up to 4 times, waiting 500, 1000, 2000, 2000 ms between sends (doubling, capped at 2 s).
- Ignore datagrams that aren't JSON or whose `method` differs.
- Give up after the last wait, about 5.5 s in total.
- Buffers of 4096 bytes are enough for any reply.

## Discovery

Broadcast a `registration` message with `register: false` to `255.255.255.255:38899` once a second; each device answers with its MAC, and the reply's source address is its IP.

```json
{"method": "registration", "params": {"phoneMac": "AAAAAAAAAAAA", "register": false, "phoneIp": "1.2.3.4", "id": "1"}}
```

```json
{"method": "registration", "env": "pro", "result": {"mac": "a8bb50aabbcc", "success": true}}
```

- `phoneMac` and `phoneIp` are ignored because `register` is false; unregistering is harmless.
- OpenWiZLight binds its discovery socket to port 38899 with `SO_REUSEADDR` and `SO_BROADCAST` set.
- Your own broadcast loops back to that socket. It has no `result`, so skip any datagram without `result.mac`.
- Keep probing for the whole window (default 5 s) and de-duplicate by MAC: a device can miss one probe and answer the next.
- The MAC is the stable identity; IPs change with DHCP. Devices store no name, so OpenWiZLight names them by kind plus the last 6 MAC digits, e.g. `RGB tunable AABBCC`.

## Reading state: getPilot

`getPilot` with empty params returns the light's current state; pushed `syncPilot` messages use the same fields.

```json
{"method":"getPilot","env":"pro","result":{"mac":"a8bb509f71d1","rssi":-54,"src":"","state":true,"sceneId":0,"temp":2700,"dimming":100}}
```

| Field | Type | Meaning |
| --- | --- | --- |
| `state` | bool | On or off |
| `dimming` | int, % | Brightness; absent on devices that don't dim, such as sockets |
| `temp` | int, K | White colour temperature; present only in white mode, 0 or absent otherwise |
| `r`, `g`, `b` | int, 0–255 | RGB channels; present only when showing a colour |
| `c`, `w` | int, 0–255 | Cool and warm white channels, mixed with RGB |
| `sceneId` | int | Running scene; 0 means none |
| `schdPsetId` | int | Present while a Rhythm schedule drives the light; treat as scene 1000 |
| `speed` | int, 10–200 | Effect speed of the running scene |
| `mac`, `rssi`, `src` | string, dBm, string | Identity, Wi-Fi signal, and what caused the last change |

The light is in exactly one mode at a time: white (`temp`), colour (`r`/`g`/`b`), or scene (`sceneId` > 0 or `schdPsetId`). Read colour back as hue and saturation with the inverse conversion in [Colour conversion](#colour-conversion).

## Controlling lights: setPilot and reboot

All changes go through `setPilot`, whose params hold only the fields being changed. Include `"state": true` with brightness, temperature, colour or scene so the call also switches the light on, as pywizlight's `turn_on` does. A success reply is `{"result": {"success": true}}`.

| Action | Params | Clamp before sending |
| --- | --- | --- |
| On / off | `{"state": true}` or `{"state": false}` | — |
| Brightness | `{"state": true, "dimming": 80}` | `minDimLevel` (default 10) to 100 |
| White temperature | `{"state": true, "temp": 2700}` | Device Kelvin range, else 1000–10000 K |
| Colour | `{"state": true, "r": 255, "g": 0, "b": 0, "w": 0}` | Values from the RGBCW conversion |
| Scene | `{"state": true, "sceneId": 4}` | An ID the device class supports |
| Scene speed | `{"speed": 100}` | 10–200 |

Setting `temp` leaves colour and scene mode, setting `r`/`g`/`b` leaves white and scene mode, and setting `sceneId` leaves both. `dimming` and `speed` can accompany any mode.

`reboot` with empty params restarts the device; it stops answering until it rejoins Wi-Fi.

## Device info and capabilities

What a device supports comes from its module name plus one config call; detect it once per device and cache it by MAC.

1. Call `getSystemConfig`. Its result has `moduleName` (e.g. `ESP01_SHRGB1C_31`), `fwVersion`, and `mac`; very old firmware has `typeId` instead of `moduleName`.
2. Call `getModelConfig` (firmware 1.22+) for `cctRange` and `minDimLevel`.
3. If that fails with -32601, call `getUserConfig` instead and read `extRange`.
4. The Kelvin range is the min and max of whichever array was found, e.g. `[2200, 2700, 6500, 6500]` gives 2200–6500 K. With no array, fall back to 1000–10000 K.

The device class comes from the second `_`-separated part of `moduleName` (`SHRGB1C` above). Check substrings in this order, because `DDTW` also contains `TW`:

| Substring | Class | Brightness | Temp | Colour | Scenes |
| --- | --- | --- | --- | --- | --- |
| `RGB` | RGB tunable | yes | yes | yes | yes |
| `DDTW` | Fan, tunable white | yes | yes | no | yes |
| `TW` | Tunable white | yes | yes | no | yes |
| `SOCKET` | Socket | no | no | no | no |
| `FANDIM` | Fan, dimmable | yes | no | no | no |
| anything else | Dimmable white | yes | no | no | if `SH` or `DH` present |

`DH` anywhere in that part marks a dual-head light with separate up and down lights. A device with only `typeId` is treated as dimmable white with scenes. No `moduleName` and no `typeId` means the device can't be identified.

## Scenes

RGB devices accept every built-in scene below; tunable and dimmable white devices accept only the marked subsets (TW = tunable white, DW = dimmable white). Sockets and fans have none.

| ID | Name | TW | DW |
| --- | --- | --- | --- |
| 1 | Ocean | | |
| 2 | Romance | | |
| 3 | Sunset | | |
| 4 | Party | | |
| 5 | Fireplace | | |
| 6 | Cozy | yes | |
| 7 | Forest | | |
| 8 | Pastel colors | | |
| 9 | Wake-up | yes | yes |
| 10 | Bedtime | yes | yes |
| 11 | Warm white | yes | |
| 12 | Daylight | yes | |
| 13 | Cool white | yes | |
| 14 | Night light | yes | yes |
| 15 | Focus | yes | |
| 16 | Relax | yes | |
| 17 | True colors | | |
| 18 | TV time | yes | |
| 19 | Plantgrowth | | |
| 20 | Spring | | |
| 21 | Summer | | |
| 22 | Fall | | |
| 23 | Deep dive | | |
| 24 | Jungle | | |
| 25 | Mojito | | |
| 26 | Club | | |
| 27 | Christmas | | |
| 28 | Halloween | | |
| 29 | Candlelight | yes | yes |
| 30 | Golden white | yes | |
| 31 | Pulse | yes | yes |
| 32 | Steampunk | yes | yes |
| 33 | Diwali | yes | |
| 34 | White | | yes |
| 35 | Alarm | yes | yes |
| 36 | Snowy sky | | |
| 40 | Dim-to-warm | yes | |

IDs a device may report but that you don't set directly: 1000 = Rhythm (a schedule, reported via `schdPsetId`), 256–265 = Custom Mode 1–10 (made in the WiZ app), 201–204 = Cinematic, Vibrant, Rhythmic, Relaxation (sync box).

## Colour conversion

A hue/saturation colour is sent as fully saturated RGB plus a warm white amount `w` (0–128). Above 50% saturation the white fades out; below it the RGB fades out. This is a port of pywizlight's `rgbcw.py`, with epsilon = 1e-5.

Hue/saturation to r, g, b, w:

1. Let the hue vector v = (cos θ, sin θ) with θ = (hue mod 360) / 360 × 2π, and s = saturation / 100.
2. The basis vectors are red at 0°, green at 120° and blue at 240°.
3. If s ≤ epsilon, the saturated RGB is (0, 0, 0). Otherwise mark each basis vector whose dot product with v exceeds cos(2π/3 − epsilon).
    1. One marked: that channel is 1, the others 0.
    2. Two marked, `first` and `second` in R, G, B order: let n = (second.y, −second.x), c0 = (v·n) / (first·n), c1 = (v − c0·first)·second. Divide both by max(c0, c1), cap each at 1, and assign them to the two marked channels.
4. If s ≥ 0.5, keep the saturated RGB and set cw = 1 − (s − 0.5) × 2. Otherwise scale the RGB by 2s and set cw = 1.
5. r, g, b = truncate(channel × 255); w = truncate(max(0, cw) × 128).

r, g, b, w back to hue/saturation:

1. hueVec = red × r/255 + green × g/255 + blue × b/255, using the same basis vectors.
2. cw = min(w, 128) / 128.
3. If cw = 1, saturation = 0.5 × |hueVec| (treat a squared length ≤ epsilon as 0). Otherwise saturation = 1 − cw / 2.
4. hue = round(atan2(y, x) in degrees), wrapped into 0–359. saturation = round(saturation × 100), clamped to 0–100.

Rounding is half-up (Kotlin's `roundToInt`); in Go use `math.Floor(x + 0.5)` to match on negative values. The inverse isn't exact, so values don't round-trip. Test vectors computed with pywizlight:

| hue | sat | r | g | b | w | read back as hue | read back as sat |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 0 | 100 | 255 | 0 | 0 | 0 | 0 | 100 |
| 100 | 50 | 88 | 255 | 0 | 128 | 100 | 44 |
| 60 | 100 | 255 | 254 | 0 | 0 | 60 | 100 |
| 210 | 65 | 0 | 127 | 255 | 89 | 210 | 65 |
| 300 | 25 | 127 | 0 | 127 | 128 | 300 | 25 |
| 0 | 0 | 0 | 0 | 0 | 128 | 0 | 0 |
| 120 | 75 | 0 | 255 | 0 | 64 | 120 | 75 |
| 359 | 90 | 255 | 0 | 5 | 25 | 359 | 90 |
| 240 | 100 | 0 | 0 | 255 | 0 | 240 | 100 |
| 30 | 50 | 255 | 127 | 0 | 128 | 30 | 43 |

## Signing

Newer firmware rejects unsigned writes with error -32602, so sign every request whenever the user has supplied a key, as pywizlight does. Signed reads are accepted too.

The key is the `udp_signing_key`: 32 hex characters (16 bytes) that the WiZ app generates under Settings > Security once local control is allowed. It appears in the app's export JSON, whose layout is undocumented, so search every nested object for that field name.

To sign a request:

1. Copy params and add `sigTs`: the current Unix time in seconds.
2. Serialize those params to compact JSON (no spaces). These exact bytes are both signed and sent.
3. `hmac` = base64 (standard, padded) of HMAC-SHA256(key bytes, params JSON).
4. Send `{"method": …, "env": "pro", "params": <the exact JSON from step 2>, "hmac": …}`.

Error -32605 means the signature didn't verify or `sigTs` is too far from the device's clock; check the key and the laptop's clock.

Test vector, computed with Python's `hmac`: key `00112233445566778899aabbccddeeff`, `sigTs` 1790441723, method `getPilot`, empty params, gives

```json
{"method":"getPilot","env":"pro","params":{"sigTs":1790441723},"hmac":"3ozvewuakaU3A3nJHhEaiMLpzgXq2fMoQqscMPuu1bI="}
```

Don't take `"env": "pro"` in a reply as a sign that the device needs signing: pywizlight's fixtures show firmware 1.11.7 replying with it too. An unsigned write failing with -32602 is the reliable signal.

## Push updates

A device sends `syncPilot` to UDP port 38900 on a registered host whenever its state changes, as long as the host renews registration every 20 s. A one-shot CLI can skip this; it's useful for a `watch` command.

1. Listen on UDP 38900 with `SO_REUSEADDR`.
2. Send each device a normal request with `register: true`. `phoneIp` is the local address that routes to the device; find it by connecting a UDP socket to the device and reading its local address, which sends nothing. `phoneMac` can be any 12 hex digits; pywizlight generates a random one.
3. Repeat step 2 every 20 s.

```json
{"method": "registration", "params": {"phoneIp": "192.168.1.20", "register": true, "phoneMac": "3fa29c01d7e4"}}
```

Pushes look like this; `params` has the same fields as a `getPilot` result, plus `mac` to say which device sent it. Ignore any other method arriving on the port, such as probes from the WiZ app.

```json
{"method":"syncPilot","id":25,"env":"pro","params":{"mac":"a8bb509f71d1","rssi":-55,"src":"udp","state":true,"sceneId":0,"temp":2700,"dimming":100}}
```

## Go implementation notes

The standard library covers everything: `net`, `encoding/json`, `crypto/hmac`, `crypto/sha256`, `encoding/base64`.

- **Requests:** `net.ListenPacket("udp4", ":0")`, then `WriteTo` and `ReadFrom` with `SetReadDeadline` for each backoff window.
- **Discovery and push sockets:** Go sets neither `SO_BROADCAST` nor `SO_REUSEADDR` by default, and Linux refuses to send to 255.255.255.255 without `SO_BROADCAST`. Set both in a `net.ListenConfig` `Control` func with `syscall.SetsockoptInt`.
- **Absent vs zero:** decode `getPilot` into a struct with pointer fields (`Dimming *int`), because a missing `dimming` (a socket) and `temp: 0` (not in white mode) mean different things.
- **Signing:** `json.Marshal` the params once, sign those bytes, and embed them as a `json.RawMessage` so the sent bytes match the signature exactly.
- **Laptops:** firewalld or ufw may drop discovery replies and pushes, since they are unsolicited inbound UDP. With a VPN, Docker or several interfaces, the broadcast may leave through only one; sending to each interface's subnet broadcast address fixes that.
- **Several lights at once:** run one goroutine per device; each request uses its own socket, so replies can't cross.
