# Status figure

`capri.js` defines the `<capri-character>` custom element and `CapriRig` SVG renderer used by both the Pi and host web UIs.

Both apps load it as `<capri-character state="…" progress="…">`. States: `idle`, `connected`, `listening`, `thinking`, `asking`, `working`, `training`, `success`, `error`, `sleeping`. Moves used while she gets about: `walk`, `run`, `skid` (each also with `Right`), `hello`, `showing`, `dancing`, `sitting`.

`world.js` draws the city and the connected computers, and moves her between them. The page calls `CapriWorld.update(...)`. After editing `capri.js` or `world.js`, copy it into both apps (`make sync` or copy to `capri-host/ui/capri.js` and `capri-pi/capri/ui/capri.js`). The tray icons are in `capri-host/assets/`.
