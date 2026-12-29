# Replay150 Studio

Studio is a control panel for a game recorder. It should feel like an app that came with the computer: calm, clear and quick.

- **One canvas:** `ui.go`, `controls.go` and the `app*.go` files draw everything. They know nothing about Windows and run in tests. `host_windows.go` is the only part that does.
- **Layers:** content sits on a quiet background in solid cards. Glass (live blur) is only for things that float above content: menus, the page bar while scrolling, messages and full-screen controls.
- **Window:** it has no Windows frame at all. `shape.go` cuts the corners and casts the shadow. The sidebar's corners share a center with the window's: 16 inside, 26 outside, 10 apart. Keep nested corners that way.
- **Type:** Inter, four weights. Page titles are 30, card titles 26, rows 14 and notes 13. Supporting text uses a quieter color, not a tiny size.
- **Color:** mint marks the main action, buffered footage, switches that are on, the current choice and keyboard focus. Icon tiles in settings rows carry the other colors.
- **Icons:** Phosphor, filled. Icons sit beside words unless the meaning is universal.
- **Settings:** a row has an icon, a name, at most one line of explanation and one control. Changes apply at once. Ask only when something would be lost, and make Cancel the default when it cannot be undone.
- **Motion:** springs, well under half a second. Nothing moves on its own except a clip or a fresh save. Windows' animation setting is respected.
- **Cost:** each frame is a list of shapes. Only areas that differ from the last list are repainted, and with nothing moving no frames are drawn. None of it runs in the recorder process.
- **Access:** every control works from the keyboard and has a name. `TestTextIsReadable` keeps text at 4.5:1 or better in both themes.
- **Sound:** short, soft and made in `sound.go`. Peaks stay near a third of full volume so a save never covers a game.
- **Copy:** say what a button does. Titles use capitals for buttons and menus, sentences everywhere else.
