/* Capri: animated character, v5 of Capri in motion. v2's drawn poses and faces, slab hair, body cut from the model sheet's own shapes.
 *
 * One dependency-free file. Use it as a custom element:
 *   <capri-character state="working" progress="0.4"></capri-character>
 * or draw it frame by frame (this is how GIF/WebP exports are made):
 *   const rig = new CapriRig(svgElement); rig.draw('idle', seconds);
 *   One loop of a state is CapriRig.STATES[name].len seconds at CapriRig.FPS.
 *
 * Every state has its own DRAWINGS: joints, torso planes and head are placed directly on the canvas. Keys say how long to move into
 * a drawing and how long to hold it. The hair is a set of big cut-paper slabs traced from the model sheet. Each slab stays rigid and
 * swings from its own root a few frames after the head, so it moves like locks of hair.
 * Black is her right side (screen left when she faces us), red is her left.
 */
(function (root) {
  'use strict';
  const C = { red: '#ff0347', green: '#01f769', rim: '#7d1fc0', black: '#10001c', white: '#ffffff', blue: '#1c62b4', dark: '#8f0a2c', ink: '#07040d' };
  const FPS = 24, TAU = Math.PI * 2, RAD = Math.PI / 180, VIEW = [-90, -150, 820, 870], CX = 320, low = y => y > 345 ? 345 + (y - 345) * 1.34 : y, GROUND = 686;
  const P = s => s.trim().split(/\s+/).map(p => p.split(',').map(Number));
  const lerp = (a, b, k) => a + (b - a) * k, mixP = (a, b, k) => [lerp(a[0], b[0], k), lerp(a[1], b[1], k)];
  const clamp = (x, a = 0, b = 1) => Math.max(a, Math.min(b, x));
  const smooth = x => { x = clamp(x); return x * x * (3 - 2 * x); };
  const hash = n => { const s = Math.sin(n * 127.1 + 311.7) * 43758.5453; return s - Math.floor(s); };
  const rnd = (n, a) => (hash(n) - .5) * 2 * a;
  const disc = (x, y, r, n = 7) => Array.from({ length: n }, (_, i) => [x + r * Math.cos(i * TAU / n), y + r * Math.sin(i * TAU / n)]);

  // ================================================================ face, in a frame centred on the mask with x along it
  const SKULL = P('-35,-6 -41,-24 -20,-28 6,-29 26,-30 40,-22 40,-14 37,-4 36,9 31,20 9,JAW -2,JAW -30,22'.replace(/JAW/g, '1000'));
  const SPIKES = [P('4,-26 26,-34 58,-84 47,-44 62,-56 58,-36 118,-46 60,-14 35,8 26,-10'), P('-24,-24 -36,-50 -37,-29 -58,-30 -42,-17 -33,4 -20,-8')]; // black needles off the head
  const MASK = P('-34,-12 -10,-13 -9,-15 14,-16 15,-15 38,-22 38,11 25,14 24,12.6 -8,14 -9,15.4 -30,15');
  const RIDGE = P('36,-4 40,-2 42,20 24,34 14,38 30,20'); // red edge light down the side of the jaw
  const almond = P('-15,-8 -10,-10 -4,-11.6 10,-12.4 13,-15 13,-6 16,0 13,6 15.5,10.4 9,9.8 -9,10 -13.5,11 -11.5,6 -12,-3'); // a squared black socket with torn corners
  const EYE_X = 16;
  const EYES = {
    open(o, x, m, lk, r) {
      const f = p => p.map(([a, b]) => [x + a * m * r, b * r]);
      o.black.push(f(almond), f(P('-2.4,-9 .8,-19 2.6,-9')), f(P('-2.4,9 -.4,14 2.6,9')), disc(x, 0, 10.4 * r, 16));
      o.ring.push(disc(x, 0, 9 * r, 18)); o.black2.push(disc(x, 0, 7.3 * r, 18));
      o.blue.push(disc(x + lk[0], lk[1], 5.5 * r, 16)); o.white.push(disc(x + lk[0] * 1.3, lk[1] * 1.3, 2.4 * r, 10));
    },
    half(o, x, m, lk, r) { EYES.open(o, x, m, lk, r); o.lid.push([[x - 17, -20], [x + 17, -20], [x + 17, -1.5], [x - 17, -.5]]); o.lash.push([[x - 15, -2], [x + 15, -3], [x + 16, -.4], [x - 14, 1]]); },
    focus(o, x, m, lk, r) { EYES.open(o, x, m, lk, r); o.lid.push([[x - 17 * m, -20], [x + 17 * m, -20], [x + 17 * m, -1], [x - 17 * m, -8]]); o.lash.push([[x - 16 * m, -9.5], [x + 17 * m, -2.5], [x + 16 * m, .4], [x - 15 * m, -6.8]]); },
    shut(o, x, m, lk, r) { const f = p => p.map(([a, b]) => [x + a * m * r, b * r]); // crossed lash, the closed eye from the GIFs
      o.black.push(f(P('-14,3.5 -8,-2 0,-4.2 8,-2.4 15,4 8,.4 0,-1 -8,1')), f(P('5,-11 3.4,-3 -.6,3 -5,8 -1.4,2 1.6,-3'))); },
    calm(o, x, m, lk, r) { o.black.push(P('-13,2 -6,5.4 2,6 13,2.6 3,8.8 -6,8.2').map(([a, b]) => [x + a * m * r, b * r])); }, // plain blink
    happy(o, x, m, lk, r) { const f = p => p.map(([a, b]) => [x + a * m * r, b * r]); o.black.push(f(P('-14,6 -7,-4.6 0,-8 7,-4.6 14,6 6,-.6 0,-3.4 -6,-.6')), f(P('-1,-5 1,-14 2,-5'))); },
    hollow(o, x, m, lk, r) { const f = p => p.map(([a, b]) => [x + a * m * r, b * r]); o.black.push(f(almond), f(P('-1.4,-9 .6,-18 1.6,-9'))); },
    blank(o, x) { o.black.push(disc(x, 0, 1.3, 5)); },
    four(o, x, m, lk, r) { EYES.open(o, x - 1.5 * m, m, [lk[0] * .6, -.4], r * .62); const n = o.black.length; // two stacked pairs
      const sh = (l, from, dy) => { for (let i = from; i < l.length; i++) l[i] = l[i].map(([a, b]) => [a, b + dy]); }, at = [n - 4, o.ring.length - 1, o.black2.length - 1, o.blue.length - 1, o.white.length - 1];
      ['black', 'ring', 'black2', 'blue', 'white'].forEach((k, i) => sh(o[k], at[i], -6.6)); const s2 = m < 0 ? .5 : .74, a2 = [o.black.length, o.ring.length, o.black2.length, o.blue.length, o.white.length];
      EYES.open(o, x + (m < 0 ? -1 : 0), m, lk, r * s2); ['black', 'ring', 'black2', 'blue', 'white'].forEach((k, i) => sh(o[k], a2[i], 6)); },
  };
  EYES.cross = (o, x, m, lk, r) => { o.black.push(P('-10,-8.5 -7,-10.5 0,-2.6 7,-10.5 10,-8.5 2.8,0 10,8.5 7,10.5 0,2.6 -7,10.5 -10,8.5 -2.8,0').map(([a, b]) => [x + a * r, b * r])); };
  EYES.giant = (o, x, m, lk, r) => EYES.open(o, x, m, [lk[0], lk[1]], r * 1.5);
  EYES.wide = (o, x, m, lk, r) => EYES.open(o, x, m, lk, r * 1.22);
  // [kind, points, jaw depth]
  const MOUTHS = {
    smile: ['line', '-9,20 -4,22.6 -1,20.4 3,23 6,19.6 12,18', 37], flat: ['line', '-7,22 7,20.6', 36], zig: ['line', '-14,22 -8,18.4 -5,23 1,18.6 3,23 14,17', 38],
    wobble: ['line', '-13,23 -9,19 -6,24 -2,19.4 2,24 6,19 11,23.4', 38],
    grin: ['white', '-20,17 -14,21 -12,18.4 -5,22 -3,19 4,21 6,17.6 12,18.4 22,13 13,24.6 8,22.6 3,28.4 -2,24.6 -8,28 -11,23.6', 40],
    fang: ['white', '-18,17.6 -9,21.6 -7,18.6 2,20.6 4,17.4 19,13 4,43 -3,43', 47], laugh: ['white', '-19,17 -11,20.6 -10,17.6 -2,21 0,17.8 8,19.6 9,16.4 20,14 11,36 5,33 1,39 -6,34 -10,36', 46],
    tall: ['white', '-11,17.5 -7,21 -5,18 1,20.6 3,17.8 11,17 10,44 6,41 3,48 -2,42.6 -6,46.6 -9,42', 55],
    yawn: ['white', '-13,21 -9,17.6 0,17 9,17.6 13,22 10,27 6,22 3,28 0,22.4 -3,28 -6,22 -10,27', 54, '-9,43 -6,37 -3,42 0,37 3,42 6,37 9,43 4,49 -4,49'],
    tri: ['white', '-7,19 -1,21 0,19 9,17 2,31 -1,31', 40], oh: ['white', '-8,18.6 -3,20.6 0,18 8,17.4 7,28 3,31 1,27.6 -3,32 -6,28', 43], shard: ['white', '-3,18 9,17.6 5,25 2,22.6 -1,24', 38],
    snore: ['white', '-2,19 5,18.6 3.4,23.6', 37],
  };
  for (const k in MOUTHS) MOUTHS[k][1] = P(MOUTHS[k][1]);

  // ================================================================ hands and feet, drawn at the wrist / ankle
  // hands point down +y. mirrored for the red side.
  const HANDS = { // drawn hanging from the wrist, 40 long
    open: P('3,0 -3,0 -6,11 -16,19 -19,30 -13,23 -5,17 -8,28 -4,40 -2,27 -0,18 7,29 13,35 10,26 5,15 13,16 20,23 15,11 6,9'),
    relax: P('3,0 -3,0 -6,13 -5,24 -6,36 -3,31 -2,22 -2,40 1,29 1,19 4,35 5,24 4,16 9,23 7,11'),
    fist: P('3,0 -3,0 -7,6 -8,14 -5,16 -7,20 -3,22 -1,19 1,23 5,21 5,18 8,19 9,13 7,6'),
    point: P('3,0 -3,0 -7,8 -7,18 -4,21 -3,17 -2,26 -1,40 2,27 3,19 6,22 8,17 10,19 8,9'),
    palm: P('3,0 -3,0 -5,9 -8,18 -9,31 -6,40 -5,27 -2,36 -0,25 3,29 5,20 8,18 17,21 16,18 8,11 5,7'),
    cup: P('3,0 -3,0 -6,10 -8,20 -7,34 -4,38 -3,24 -1,40 2,38 2,24 6,35 8,32 5,18 12,20 16,16 8,9'),
    peace: P('3,0 -3,0 -6,11 -7,18 -13,37 -9,32 -2,20 1,40 3,28 4,19 7,21 9,16 5,17 10,12 7,7'),
  };
  // ================================================================ the body, cut from the front view of the model sheet
  // Every piece is the sheet's own outline (sheet pixels), stored against the bone it belongs to: [how far along, how far to the side].
  const K = .8, FAT = 1.1, LEN = { thigh: 122, shin: 142, upper: 66, fore: 84 };
  const onBone = (a, b, ...l) => { const dx = b[0] - a[0], dy = b[1] - a[1], L = Math.hypot(dx, dy), x = dx / L, y = dy / L; return l.map(q => P(q).map(([X, Y]) => [((X - a[0]) * x + (Y - a[1]) * y) / L, (-(X - a[0]) * y + (Y - a[1]) * x) * K * FAT])); };
  const SHEET = {
    legL: { thigh: onBone([194, 545], [203, 697], '173,534 187,538 214,574 218,592 217,650 214,680 211,697 194,697 188,670 182,640 176,600 174,552', '174,552 187,538 200,556 214,574 216,592 214,618 178,594'), shin: onBone([203, 697], [219, 872], '193,690 212,690 219,720 228,750 225,785 221,810 221,830 226,874 212,874 212,830 206,800 199,750 194,714'), foot: onBone([219, 872], [206, 978], '212,868 226,868 229,885 237,912 239,945 234,949 230,915 223,920 216,962 206,978 204,975 206,940 210,905 213,888') },
    legR: { thigh: onBone([240, 566], [272, 716], '215,556 246,548 262,590 268,640 271,700 281,718 264,718 255,690 243,662 229,628 218,596', '234,594 244,601 227,620 223,609', '229,628 268,645 268,653 235,639'), shin: onBone([272, 716], [313, 885], '262,708 278,708 292,745 300,765 303,800 310,858 319,888 308,888 295,845 275,800 267,770 266,745'), foot: onBone([313, 885], [339, 985], '306,880 318,880 330,915 337,940 343,983 335,984 319,965 313,915') },
    armA: { upper: onBone([210, 402], [152, 446], '218,392 206,414 207,418 188,429 170,441 153,458 147,452 150,433 170,424 194,404', '194,404 219,380 227,385 216,406 207,411 207,417 199,421'), fore: onBone([152, 446], [90, 489], '158,431 160,446 150,459 127,469 97,481 93,496 85,494 90,480 103,467 117,453 133,439 152,430') },
    armB: { upper: onBone([274, 398], [284, 482], '262,400 274,389 285,389 286,470 292,484 275,490 273,460 269,430 262,428', '270,426 286,429 286,449 270,441'), fore: onBone([284, 482], [312, 588], '275,476 288,468 294,486 300,506 304,530 309,568 316,590 308,592 302,564 293,544 282,526 273,510') },
  };
  // the torso hangs between three lines: shoulders, waist, hips. [which half, across, down]
  const RIBS = [[244, 396, 32], [227, 468, 17.5], [210, 535, 43]], onRibs = q => P(q).map(([x, y]) => { const i = y < 468 ? 0 : 1, A = RIBS[i], B = RIBS[i + 1], v = (y - A[1]) / (B[1] - A[1]), c = lerp(A[0], B[0], v), w = Math.max(12, lerp(A[2], B[2], v)); return [i, (x - c) / w, v]; });
  const TORSO = { black: onRibs('218,381 231,379 240,392 257,387 271,388 272,392 263,400 262,427 256,446 245,462 234,484 233,500 241,521 249,541 214,545 174,532 167,515 190,490 211,461 210,430 206,414 212,400'), neck: onRibs('236,372 256,372 257,387 262,397 240,400 232,392'),
    red: ['226,400 233,405 236,401 243,390 249,387 252,389 245,398 244,406 249,407 253,426 245,434 241,433 233,441 238,443 233,448 216,460 214,443 214,437 218,440 212,423 215,421 212,417 217,406', '262,400 274,389 280,389 274,412 262,428', '219,464 225,458 234,483 240,501 221,491 218,478', '216,467 217,494 224,500 239,526 188,530 170,514 200,489'].map(onRibs), green: ['190,487 208,463 214,459 214,463 202,480 198,484', '230,389 237,393 235,397 230,394'].map(onRibs), straps: ['258,385 271,392 262,400 262,431 254,428 253,406 248,400 249,388', '254,427 263,427 256,447 225,468 216,463 216,459 245,437'].map(onRibs) };
  const WRAP = { top: onRibs('170,514 188,530 239,526 249,541 253,545'), hem: onBone([240, 566], [272, 716], '259,567 266,596 268,626 244,601 234,594 214,573')[0], left: onRibs('187,538 173,552 172,535'),
    veins: ['194,534 205,560', '216,532 227,564', '230,531 259,589', '240,531 246,561', '204,541 224,579'].map(onRibs), low: onBone([240, 566], [272, 716], '226,563 265,605', '235,576 266,616') };

  // ================================================================ the hair
  // Traced from the front view of the model sheet. Units are sheet pixels x3; toHead() moves them to pixels around the middle of the mask.
  // Every slab: [name, root x,y (where it is attached), lag in frames, outline]. Order does not matter, they are one colour and fuse.
  const HAIR_K = .272, toHead = ([x, y]) => [(x - 757) * HAIR_K, (y - 1020) * HAIR_K * (y < 1020 ? .9 : .95)];
  const slab = ([name, root, lag, pts]) => { const r = toHead(root), p = P(pts).map(toHead); let far = 0; p.forEach(q => { far = Math.max(far, Math.hypot(q[0] - r[0], q[1] - r[1])); }); let sx = 0, sy = 0; p.forEach(q => { sx += q[0] - r[0]; sy += q[1] - r[1]; }); return { name, root: r, lag, pts: p, far, dir: Math.atan2(sy, sx) }; };
  const SLABS = [
    ['core', [757, 860], 0, '300,590 590,530 700,500 920,610 1090,760 1200,840 1130,985 850,1060 800,1000 690,1010 640,1085 520,1040 385,960 280,900'],
    ['wingTop', [440, 640], 3, '162,418 243,408 236,398 330,288 480,70 500,102 474,108 472,138 345,300 385,252 412,282 386,290 394,500 405,545 560,560 560,760 330,760 270,602 240,600 236,617 206,618'],
    ['wing', [560, 800], 2, '55,840 290,580 640,560 660,900 520,1050 385,985 330,1150 312,1226 230,1217 236,1205 275,1076 268,1070 222,1092'],
    ['jaw', [620, 900], 2, '385,985 420,880 700,860 690,1000 640,1092 602,985 556,1212'],
    ['beam', [560, 620], 3, '405,315 852,204 858,180 888,190 920,120 938,152 1022,60 984,112 1000,130 950,152 950,180 868,216 882,236 908,222 886,266 858,262 590,540 640,700 405,720'],
    ['mast', [860, 640], 3, '650,500 680,520 735,430 830,445 910,302 906,350 888,415 1100,183 1135,190 1122,222 1148,262 1055,445 1010,512 920,495 916,640 900,820 680,760'],
    ['hook', [1100, 250], 5, '1060,300 1118,222 1222,226 1238,190 1250,190 1262,32 1270,250 1282,248 1288,345 1310,370 1304,440 1283,505 1276,364 1205,292 1148,262 1100,350'],
    ['fork', [980, 780], 3, '912,622 1012,572 1032,515 1030,560 1052,545 1060,452 1073,455 1085,775 1055,780 1100,812 1060,920 880,880'],
    ['needle', [1140, 880], 4, '1205,298 1212,700 1205,840 1200,960 1040,960 1098,812 1125,680 1155,660'],
    ['tail', [1080, 900], 4, '1040,860 1205,818 1255,775 1300,780 1303,825 1348,658 1318,1080 1323,1220 1290,1258 1284,1240 1300,1148 1175,1163 1152,1390 1130,985 1090,1000'],
    ['cheek', [960, 940], 2, '860,900 1140,860 1150,960 1063,1070 1000,985 984,1000 1005,1050 938,1110 982,1188 850,1070 762,1140 800,1090 846,1040'],
    ['shard', [800, 300], 6, '668,25 780,66 890,84 916,96 960,74 880,150 856,143 818,186 832,152 782,82'],
  ].map(slab);
  const BLACKS = [ // the black layer underneath
    ['b1', [470, 860], 3, '385,940 450,860 520,1000 408,1045 345,1210 306,1335 300,1210'],
    ['b2', [520, 1000], 4, '405,1000 560,960 560,1165 545,1192 528,1235 505,1222 498,1190 455,1142 470,1096 408,1080'],
    ['b3', [610, 900], 2, '600,960 640,960 660,1100 632,1135 560,1212'],
    ['b7', [1000, 900], 3, '1000,960 1130,940 1180,1150 1130,1260 1096,1120 1062,1060'],
  ].map(slab);
  const CUTS = [ // black blades lying on top of the red
  ].map(slab);
  const fin = (l, X, Y) => l.map(q => P(q).map(([x, y]) => [(x - X) * .8, (y - Y) * .8])); // sheet pixels, measured from each ankle
  const HAND = 1.12; const FINS = { green: fin(['180,657 185,656 188,675 190,704 204,876 200,875 194,850 190,842 178,823 174,800 155,700 148,688 154,701 178,703 178,690 172,670', '169,792 172,800 176,840 178,880 183,920 186,928 180,934 171,905 168,900 158,870 143,835 148,842 167,822', '200,890 203,890 209,920 208,938 197,940 200,920'], 219, 872),
    red: fin(['389,722 392,725 382,760 372,820 362,880 355,937 348,925 335,912 336,850 336,797 340,808 344,804 368,790 380,725 385,724'], 313, 885) };
  // how the hair sits: [trail, lift, droop, bristle, bed]. trail + drags it to screen right, lift raises the hanging slabs, droop lets the top fall
  const HAIR = { rest: [0, 0, 0, 0, 0], left: [.45, .05, 0, 0, 0], right: [-.45, .05, 0, 0, 0], sway: [-.25, 0, .06, 0, 0], up: [.1, .7, -.12, .25, 0], bristle: [0, .75, -.1, 1, 0], lift: [0, 1, -.1, .1, 0], drag: [0, -.35, .75, 0, 0], limp: [0, -.15, .42, 0, 0], bed: [0, .1, .2, 0, 1], desk: [.75, .35, .1, 0, 0], asleep: [.2, -.3, .85, 0, 1] };
  // white and pink flecks. A fixed field the hair cuts through like printed grain, thick and white at the top, thin near the face
  const fleck = (x, y, r) => { const f = v => Math.round(v * 10) / 10; return `M${f(x - r)} ${f(y)}l${f(r * .7)} ${f(-r)}l${f(r)} ${f(r * .4)}l${f(-r * .3)} ${f(r)}l${f(-r * .9)} ${f(r * .3)}Z`; };
  const FIELD = [-300, -330, 640, 500]; let field = null; // drawn once, shared by every rig on the page
  const grain = () => { if (field) return field; const c = document.createElement('canvas'), [X, Y, w, h] = FIELD, z = 2; c.width = w * z; c.height = h * z; const g = c.getContext('2d'); let sd = 7; const rand = () => (sd = (sd * 16807) % 2147483647) / 2147483647;
    const cover = y => { const t = [[-300, .99], [-230, .96], [-190, .8], [-150, .56], [-110, .33], [-70, .18], [-20, .08], [40, .045], [170, .03]]; let i = 0; while (i < t.length - 2 && y > t[i + 1][0]) i++; return lerp(t[i][1], t[i + 1][1], clamp((y - t[i][0]) / (t[i + 1][0] - t[i][0]))); }, tint = ['#ffffff', '#ffe6ee', '#ffc2d2', '#ffa3bb'];
    for (let y = Y; y < Y + h; y += 2) { const want = -Math.log(1 - cover(y)) * w * 2; let got = 0; while (got < want) { const r = .32 + .5 * rand() + (rand() < .1 ? 1.1 * rand() : 0) + (rand() < .012 ? 1 : 0); got += Math.PI * r * r; g.fillStyle = tint[Math.floor(rand() * 4 * (y < -150 ? .8 : 1))]; g.beginPath(); g.ellipse((X * -1 + X + w * rand()) * z, (y - Y + 2 * rand()) * z, r * z, r * z * (.75 + .25 * rand()), rand() * 3, 0, TAU); g.fill(); } }
    return field = c.toDataURL('image/png'); };
  let GRAIN = ''; for (let i = 0; i < 70; i++) GRAIN += fleck(4 + 132 * hash(i * 1.9 + 2), 4 + 132 * hash(i * 4.3 + 7), .4 + 1.1 * Math.pow(hash(i * 6.1), 3)); // lighter grain for the red on her body

  // ================================================================ drawings
  // h: head [x, y, tilt, size, turn -1..1]   n: base of the neck   s, w, p: shoulders, waist, hips [her right x,y, her left x,y]
  // A, B: black arm, red arm [elbow x,y, wrist x,y, hand angle, hand size]   L, R: black leg, red leg [knee x,y, ankle x,y, foot turn -1..1, foot tilt]
  // t: mane. e, m: eyes, mouth. gA, gB: hands. z: what is in front of what.
  const FRONT = ['legR', 'torso', 'skirt', 'legL', 'head', 'armA', 'armB'];
  const D = {};
  const draw = (name, o, base) => (D[name] = { e: ['open', 'open'], m: 'smile', l: [0, 0], gA: 'relax', gB: 'relax', er: [1, 1], my: 1, sq: [1, 1], wd: [1, 1, 1], flip: 0, z: FRONT, br: 1, fl: 1, air: 0, fin: 1, art: null, ...(base ? D[base] : {}), ...o, name });

  // ---- idle: stands with her weight on one leg, shifts to the other, stretches
  draw('idleA', { er: [.86, 1.08], gA: 'open', h: [300, 174, -16, 1, -.35], n: [311, 220], s: [278, 244, 346, 229], w: [303, 300, 333, 296], p: [274, 335, 344, 351], A: [238, 286, 190, 326, 46, 1.05], B: [372, 292, 390, 364, -8, 1.05], gB: 'relax', L: [284, 442, 284, 540, -.75, 0], R: [372, 440, 384, 540, .75, 0], t: HAIR.rest });
  draw('idleB', { h: [344, 175, 9, 1, .4], n: [332, 220], s: [296, 229, 364, 244], w: [310, 296, 340, 300], p: [302, 351, 370, 335], A: [232, 284, 284, 338, -52, 1], gA: 'fist', B: [406, 296, 424, 350, -14, 1.05], gB: 'relax', L: [276, 440, 284, 540, -.75, 0], R: [366, 442, 384, 540, .75, 0], t: HAIR.sway });
  draw('idleC', { h: [322, 162, 3, 1, 0], n: [322, 212], s: [286, 224, 358, 224], w: [306, 294, 336, 294], p: [288, 342, 354, 342], A: [232, 280, 272, 338, -40, 1], B: [408, 268, 436, 322, -18, 1.05], gA: 'fist', gB: 'open', e: ['open', 'open'], m: 'smile', L: [282, 440, 284, 540, -.7, 0], R: [370, 440, 384, 540, .7, 0], t: HAIR.limp });



  // The drawings below are in final canvas positions (raw): floor at 686, ankles at 606 because she stands on her toes.
  const SA = { raw: 1, n: [316, 232], s: [284, 252, 350, 240], w: [303, 312, 333, 308], p: [276, 346, 344, 360], L: [276, 480, 284, 606, -.75, 0], R: [380, 480, 384, 606, .75, 0], t: HAIR.rest }; // weight on her black leg
  const SB = { raw: 1, n: [330, 232], s: [292, 240, 360, 252], w: [310, 308, 340, 312], p: [300, 360, 368, 346], L: [262, 480, 284, 606, -.75, 0], R: [388, 480, 384, 606, .75, 0], t: HAIR.sway }; // weight on her red leg
  const HIP_A = [226, 298, 286, 344, -52, 1], HIP_B = [414, 296, 360, 344, 52, 1]; // fists on hips

  // ---- idle extras: what she glitches into
  draw('idleX', { ...SA, h: [322, 200, 8, 1, .2], n: [318, 240], s: [290, 252, 346, 244], w: [304, 316, 332, 312], p: [284, 364, 348, 358], A: [224, 268, 152, 292, 70, 1.1], B: [410, 262, 486, 278, -78, 1.1], gA: 'open', gB: 'open', e: ['wide', 'wide'], m: 'laugh', L: [226, 480, 208, 600, -.9, 0], R: [400, 478, 430, 600, .9, 0], t: HAIR.up });
  draw('idleU', { ...SB, flip: 1, h: [326, 194, -10, 1.04, 0], A: [236, 288, 170, 262, 112, 1.05], B: HIP_B, gA: 'open', gB: 'fist', e: ['open', 'half'], m: 'fang', t: HAIR.left }); // hangs upside down

  // ---- thinking: ponders among her pages, pulls one, goes over it with a lens, finds it
  draw('findA', { ...SB, h: [330, 190, 10, 1, .1], A: [250, 330, 366, 334, -88, 1], B: [404, 322, 353, 235, 138, 1], gA: 'relax', gB: 'point', e: ['open', 'half'], l: [-1.6, -2.6], m: 'flat', z: ['legR', 'torso', 'skirt', 'legL', 'head', 'armA', 'armB'] });
  draw('findB', { ...SA, h: [300, 200, -12, 1, -.6], n: [310, 238], A: [236, 312, 184, 336, 84, 1], B: HIP_B, gA: 'cup', gB: 'fist', e: ['focus', 'focus'], l: [-2, 1.6], m: 'zig', t: HAIR.left });
  draw('findC', { ...SA, h: [284, 218, -16, 1.04, -.5], n: [298, 252], s: [268, 270, 332, 256], w: [298, 322, 328, 316], A: [222, 322, 180, 342, 84, 1], B: [366, 336, 284, 262, 176, 1], gA: 'cup', gB: 'fist', e: ['focus', 'wide'], l: [-1.4, 1], er: [.9, 1], m: 'oh', t: HAIR.left });
  draw('findD', { ...SB, h: [330, 184, 8, 1.06, .1], A: [220, 280, 168, 236, 128, 1], B: [414, 300, 470, 316, -76, 1.05], gA: 'cup', gB: 'open', e: ['wide', 'wide'], m: 'laugh', t: HAIR.up });

  // ---- working: panels either side of her
  draw('deskA', { ...SA, h: [306, 192, -6, 1, -.45], A: [236, 306, 166, 304, 84, 1], B: [404, 306, 474, 312, -84, 1], e: ['focus', 'focus'], l: [-2, .6], m: 'zig', fin: 1 });
  draw('deskB', { ...SB, h: [346, 192, 9, 1, .6], A: HIP_A, B: [414, 300, 486, 300, -88, 1.05], gA: 'fist', gB: 'open', l: [2, .6], m: 'grin', fin: 1, t: HAIR.right });
  draw('deskC', { ...SA, h: [274, 204, -14, 1.02, -.6], n: [288, 240], s: [256, 256, 320, 246], w: [294, 314, 324, 310], A: [214, 298, 138, 286, 88, 1], B: [382, 306, 350, 346, 50, 1], gA: 'point', gB: 'fist', l: [-2.2, .4], m: 'flat', fin: 1, t: HAIR.left });
  draw('deskD', { ...SA, h: [320, 214, 0, 1, 0], n: [320, 252], s: [288, 264, 352, 264], w: [304, 322, 336, 322], p: [284, 368, 352, 368], A: [246, 330, 330, 338, -70, 1], B: [394, 330, 312, 326, 70, 1], gA: 'fist', gB: 'fist', e: ['shut', 'shut'], m: 'zig', fin: 1, t: HAIR.limp });
  draw('deskE', { ...SA, h: [320, 184, 0, 1.06, 0], n: [320, 230], s: [286, 244, 354, 244], w: [304, 308, 336, 308], A: [222, 262, 150, 280, 76, 1.1], B: [418, 262, 490, 280, -76, 1.1], gA: 'open', gB: 'open', e: ['wide', 'wide'], m: 'laugh', fin: 1, t: HAIR.up });

  // ---- training: a workout inside the loading ring
  const GYM = { raw: 1, n: [320, 238], s: [286, 250, 354, 250], w: [304, 314, 336, 314], p: [286, 360, 354, 360], L: [246, 480, 262, 606, -.8, 0], R: [394, 480, 396, 606, .8, 0], gA: 'fist', gB: 'fist', t: HAIR.rest };
  draw('gymA', { ...GYM, h: [320, 196, 0, 1, 0], A: [240, 300, 226, 372, 4, 1], B: [400, 300, 414, 372, -4, 1], e: ['focus', 'focus'], m: 'flat' });
  draw('gymB', { ...GYM, h: [330, 198, 9, 1, .15], s: [286, 244, 354, 256], p: [282, 356, 350, 364], A: [240, 312, 192, 262, 150, 1], B: [404, 306, 418, 378, -4, 1], e: ['shut', 'shut'], m: 'zig', t: HAIR.right });
  draw('gymC', { ...GYM, h: [310, 198, -9, 1, -.15], s: [286, 256, 354, 244], p: [290, 364, 358, 356], A: [236, 306, 222, 378, 4, 1], B: [400, 312, 448, 262, -150, 1], e: ['shut', 'shut'], m: 'zig', t: HAIR.left });
  draw('gymD', { ...GYM, h: [320, 212, 0, 1, 0], n: [320, 250], s: [286, 262, 354, 262], w: [304, 324, 336, 324], p: [284, 374, 356, 374], A: [236, 322, 186, 322, 96, 1], B: [404, 322, 454, 322, -96, 1], e: ['shut', 'shut'], m: 'wobble', t: HAIR.limp });
  draw('gymE', { ...GYM, h: [320, 188, 0, 1.06, 0], n: [320, 234], A: [238, 298, 186, 244, 156, 1], B: [402, 298, 454, 244, -156, 1], e: ['happy', 'happy'], m: 'laugh', t: HAIR.up });

  // ---- plugged in: the cable goes into the box next to her
  draw('cordA', { ...SA, h: [302, 196, -10, 1, -.4], A: [238, 306, 198, 350, 178, 1], B: HIP_B, gA: 'fist', gB: 'fist', e: ['open', 'half'], l: [-2, 2], m: 'grin' });
  draw('cordB', { ...SB, h: [340, 208, 10, 1, -.3], n: [332, 246], A: [212, 286, 184, 226, 168, 1], B: [420, 300, 468, 336, -40, 1], gA: 'fist', gB: 'open', e: ['focus', 'focus'], l: [-2.4, 0], m: 'grin', t: HAIR.right });
  draw('cordC', { ...SA, h: [250, 276, -16, 1, -.6], n: [262, 312], s: [234, 328, 292, 314], w: [272, 382, 302, 376], p: [272, 424, 336, 430], L: [176, 500, 206, 606, -.9, 0], R: [372, 500, 398, 606, .8, 0], A: [180, 376, 122, 414, 84, 1], B: [352, 350, 418, 322, -96, 1], gA: 'fist', gB: 'open', e: ['shut', 'shut'], m: 'zig', t: HAIR.left });
  draw('cordD', { ...SB, h: [334, 186, 8, 1.05, 0], A: [240, 296, 186, 286, 104, 1.05], B: [416, 296, 472, 286, -104, 1.05], gA: 'open', gB: 'open', e: ['wide', 'wide'], l: [-2, 1], m: 'laugh', t: HAIR.up });
  draw('cordE', { ...SA, h: [252, 220, -13, 1, -.15], n: [258, 258], s: [230, 274, 290, 262], w: [270, 330, 300, 324], p: [282, 374, 348, 372], L: [292, 490, 290, 606, -.7, 0], R: [372, 490, 354, 606, .4, 0], A: [186, 330, 112, 322, 74, 1], B: [368, 318, 326, 360, 52, 1], gA: 'relax', gB: 'fist', e: ['open', 'open'], m: 'grin', t: HAIR.left, z: ['legR', 'torso', 'skirt', 'legL', 'head', 'armA', 'armB'] }); // leans on it
  draw('cordF', { h: [262, 214, 6, 1, .2], B: [366, 318, 424, 300, -120, 1.05], gB: 'peace', e: ['open', 'shut'], m: 'fang', t: HAIR.sway }, 'cordE');

  // ---- done: the sign slams down, she dusts off her hands and shows it off
  const LOW = o => { const q = { ...o }; for (const c of ['n', 's', 'w', 'p']) q[c] = o[c].map((v, i) => i % 2 ? v + 14 : v); return q; }, DA = LOW(SA), DB = LOW(SB);
  draw('doneA', { ...DA, h: [312, 206, -4, 1, -.1], A: [230, 316, 200, 372, 14, 1], B: [410, 316, 432, 372, -14, 1], gA: 'open', gB: 'open', e: ['open', 'open'], l: [0, -3], m: 'oh', t: HAIR.limp });
  draw('doneB', { ...DA, h: [304, 212, -8, 1, -.35], A: [222, 326, 206, 282, -110, 1.05], B: [372, 336, 246, 296, 96, 1.05], gA: 'palm', gB: 'palm', e: ['shut', 'shut'], m: 'smile', t: HAIR.limp });
  draw('doneC', { ...DB, h: [338, 204, 12, 1.05, .2], A: [222, 206, 212, 138, 180, 1.1], B: [416, 312, 362, 358, 52, 1], gA: 'point', gB: 'fist', e: ['open', 'shut'], er: [1.08, 1], m: 'grin', t: HAIR.limp });
  draw('doneD', { ...DA, h: [302, 206, -12, 1.05, -.2], A: [224, 312, 284, 358, -52, 1], B: [410, 304, 476, 318, -82, 1.05], gA: 'fist', gB: 'open', e: ['happy', 'happy'], m: 'laugh', t: HAIR.limp });
  draw('doneE', { ...DB, h: [340, 200, 8, 1.06, .1], A: [214, 290, 150, 312, 70, 1.1], B: [420, 294, 490, 308, -72, 1.1], gA: 'open', gB: 'open', e: ['wide', 'wide'], m: 'fang', t: HAIR.sway });

  // ---- listening: leans into the sound with a hand behind her ear
  draw('hearA', { h: [350, 198, 17, 1, -.2], n: [338, 240], s: [300, 246, 364, 258], w: [302, 308, 330, 312], p: [272, 344, 334, 360], A: [252, 292, 280, 340, -48, 1], gA: 'fist', B: [452, 296, 424, 226, 160, 1], gB: 'cup', l: [2.2, .4], m: 'flat', L: [262, 448, 246, 540, -.6, 0], R: [366, 446, 372, 540, .85, 0], t: HAIR.right });
  draw('hearB', { h: [366, 210, 18, 1.04, -.1], n: [352, 252], s: [312, 254, 374, 272], w: [304, 312, 330, 320], p: [268, 344, 326, 364], A: [250, 298, 282, 344, -48, 1], gA: 'fist', B: [476, 314, 450, 246, 164, 1.05], gB: 'cup', l: [2.6, .6], er: [1, 1.1], m: 'oh', L: [256, 448, 238, 540, -.6, 0], R: [370, 450, 376, 540, .9, 0], t: HAIR.right }, 'hearA');
  draw('hearC', { h: [346, 192, 8, 1, .1], n: [336, 236], e: ['calm', 'calm'], m: 'smile', s: [300, 244, 364, 252], B: [450, 292, 420, 222, 160, 1] }, 'hearA');


  // ---- asking: holds the lock out on a flat palm and waits
  draw('askA', { h: [308, 178, -11, 1, -.35], n: [317, 224], s: [286, 240, 352, 236], w: [308, 302, 338, 300], p: [286, 340, 352, 351], A: [244, 304, 180, 290, 98, 1], gA: 'palm', B: [412, 286, 362, 338, 52, 1], gB: 'fist', l: [-1, .2], L: [292, 446, 284, 540, -.75, 0], R: [374, 442, 380, 540, .7, 0], t: HAIR.rest, br: .7, fl: .6 });
  draw('askB', { h: [318, 180, 11, 1, -.05], n: [319, 225], A: [242, 300, 176, 278, 98, 1], l: [0, 0], m: 'smile' }, 'askA');




  // ---- confused: scratches her head, then shrugs
  draw('huhA', { h: [312, 186, -16, 1, -.2], n: [322, 230], s: [288, 246, 354, 238], w: [308, 306, 338, 304], p: [288, 348, 354, 348], A: [226, 236, 262, 166, -160, 1], gA: 'open', B: [408, 292, 414, 348, -4, 1], gB: 'relax', er: [.85, 1.15], l: [1.4, -1.8], m: 'wobble', L: [286, 446, 294, 540, -.7, 0], R: [366, 446, 356, 540, .7, 0], t: HAIR.rest });
  draw('huhB', { h: [328, 188, 17, 1, .2], n: [320, 232], s: [284, 232, 356, 234], w: [306, 304, 336, 304], p: [286, 348, 352, 348], A: [234, 314, 184, 264, 122, 1], B: [406, 314, 456, 266, -122, 1], gA: 'palm', gB: 'palm', e: ['wide', 'open'], l: [0, 0], m: 'oh', L: [282, 446, 276, 540, -.6, 0], R: [364, 446, 374, 540, .6, 0], t: HAIR.right });
  draw('huhC', { h: [330, 190, 8, 1.05, .5], e: ['cross', 'cross'], m: 'zig', t: HAIR.bristle }, 'huhB');

  // ---- sleeping: yawns, sinks, curls up on her side in her own hair
  draw('napA', { h: [316, 184, -12, 1, -.1], n: [320, 232], s: [286, 244, 354, 242], w: [306, 306, 336, 304], p: [286, 346, 352, 346], A: [236, 220, 262, 150, -170, 1], B: [410, 216, 398, 146, 172, 1], gA: 'fist', gB: 'fist', e: ['calm', 'calm'], m: 'yawn', L: [270, 446, 280, 540, -.7, 0], R: [372, 446, 368, 540, .7, 0], t: HAIR.rest });
  // from here on the numbers are final canvas positions (raw)
  const SIT = ['legL', 'torso', 'legR', 'skirt', 'armA', 'head', 'armB'];
  draw('napT', { raw: 1, h: [318, 196, -8, 1, -.4], n: [326, 236], s: [302, 252, 354, 248], w: [318, 314, 346, 312], p: [302, 362, 366, 364], wd: [.86, 1, .9], A: [262, 310, 246, 384, 14, 1], B: [396, 310, 410, 384, -10, 1], gA: 'relax', gB: 'relax', e: ['half', 'half'], m: 'flat', L: [240, 480, 284, 612, -.9, 0], R: [290, 485, 326, 612, -.9, 0], t: HAIR.right, z: SIT, fin: 0 });
  draw('napB', { seat: 1, raw: 1, h: [326, 336, -4, 1, -.4], n: [354, 376], s: [334, 392, 384, 384], w: [376, 448, 404, 442], p: [388, 498, 446, 506], wd: [.76, 1, .8], A: [322, 456, 296, 514, 16, 1], B: [424, 446, 470, 500, -40, 1], gA: 'relax', gB: 'open', e: ['half', 'half'], m: 'flat', L: [280, 500, 300, 640, -1, -40], R: [310, 505, 330, 638, -1, -40], t: HAIR.lift, z: SIT, fin: 0 });
  draw('napC', { seat: 1, raw: 1, h: [392, 502, -22, 1, -.3], n: [432, 520], s: [414, 546, 462, 530], w: [452, 598, 484, 588], p: [430, 650, 486, 658], wd: [.74, 1, .78], A: [340, 580, 366, 612, -40, 1], B: [484, 606, 398, 634, 70, 1], gA: 'relax', gB: 'relax', e: ['shut', 'shut'], m: 'flat', L: [402, 546, 312, 664, -1, -62], R: [432, 546, 340, 662, -1, -62], t: HAIR.asleep, z: ['legL', 'torso', 'legR', 'skirt', 'armA', 'armB', 'head'], br: 1.3, fl: .35, fin: 0 });
  draw('napD', { h: [391, 507, -24, 1, -.3], m: 'snore' }, 'napC');
  // ---- on the move, drawn going left. Going right is the same drawings in a mirror, colours kept on their own sides
  const GO = { raw: 1, h: [292, 196, -7, 1, -.85], n: [304, 238], s: [280, 250, 336, 246], w: [302, 312, 330, 310], p: [284, 352, 344, 354], wd: [.86, 1, .86], gA: 'relax', gB: 'relax', l: [-2, 0], m: 'smile', t: [.75, .05, 0, 0, 0], fin: .55, z: ['armB', 'legR', 'torso', 'skirt', 'legL', 'head', 'armA'] };
  const low1 = (o, y) => { const q = { ...o }; for (const c of ['h', 'n', 's', 'w', 'p']) q[c] = o[c].map((v, i) => i === 1 || (i === 3 && c !== 'h') ? v + y : v); return q; };
  const FRONT_A = [236, 318, 178, 350, 58, 1], BACK_A = [306, 330, 356, 384, -36, 1], FRONT_B = [298, 330, 236, 366, 56, 1], BACK_B = [386, 318, 434, 366, -44, 1], MID_A = [262, 330, 252, 396, 8, 1], MID_B = [352, 330, 350, 396, 0, 1];
  const STEP = { reach: [246, 466, 200, 584, -1, -44], land: [250, 482, 236, 606, -1, -10], under: [306, 482, 312, 606, -.9, 0], push: [352, 480, 386, 598, -.8, 12], trail: [366, 480, 432, 582, -.6, 34], lift: [330, 484, 418, 548, -.5, 48], swing: [254, 462, 300, 566, -.8, 22], up: [232, 456, 214, 570, -1, -26] };
  [['A', 'reach', 'trail', BACK_A, FRONT_B, 4], ['B', 'land', 'lift', MID_A, MID_B, 10], ['C', 'under', 'swing', FRONT_A, MID_B, 0], ['D', 'push', 'up', FRONT_A, BACK_B, -5],
    ['E', 'trail', 'reach', FRONT_A, BACK_B, 4], ['F', 'lift', 'land', MID_A, MID_B, 10], ['G', 'swing', 'under', BACK_A, FRONT_B, 0], ['H', 'up', 'push', BACK_A, FRONT_B, -5]]
    .forEach(([n, l, r, a, b, y]) => draw('walk' + n, { ...low1(GO, y), A: a, B: b, L: STEP[l], R: STEP[r] }));
  const RUN = { ...GO, h: [250, 214, -20, 1.03, -.8], n: [272, 252], s: [252, 270, 308, 256], w: [288, 324, 314, 314], p: [286, 360, 344, 352], gA: 'open', gB: 'open', e: ['focus', 'focus'], m: 'grin', t: [1.5, .25, 0, .25, 0], fin: .2 };
  draw('runA', { ...low1(RUN, -18), A: [312, 318, 372, 292, -112, 1], B: [250, 330, 180, 300, 118, 1], L: [196, 402, 142, 508, -1, -46], R: [388, 432, 492, 480, -.4, 74] });
  draw('runB', { ...low1(RUN, 10), A: [268, 338, 246, 398, 16, 1], B: [322, 340, 340, 400, -14, 1], L: [252, 482, 268, 606, -1, -6], R: [320, 486, 408, 512, -.4, 66] });
  draw('runC', { ...low1(RUN, -18), A: [206, 330, 140, 304, 116, 1], B: [368, 306, 432, 288, -108, 1], L: [388, 432, 492, 480, -.4, 74], R: [196, 402, 142, 508, -1, -46] });
  draw('runD', { ...low1(RUN, 10), A: [268, 338, 246, 398, 16, 1], B: [322, 340, 340, 400, -14, 1], L: [320, 486, 408, 512, -.4, 66], R: [252, 482, 268, 606, -1, -6] });
  // skids to a stop, weight thrown back
  draw('stop', { ...GO, h: [330, 214, 12, 1, -.7], n: [334, 254], s: [306, 270, 362, 262], w: [316, 326, 346, 324], p: [292, 372, 354, 374], A: [252, 300, 190, 262, 122, 1], B: [410, 300, 466, 262, -126, 1], gA: 'open', gB: 'open', e: ['wide', 'wide'], m: 'oh', L: [232, 482, 172, 590, -1, -38], R: [352, 494, 372, 606, -.9, 0], t: [-1, .2, 0, 0, 0] });
  // ---- hello
  draw('hiA', { ...SB, h: [340, 192, 12, 1.03, -.1], A: [226, 214, 196, 148, 158, 1.1], B: HIP_B, gA: 'open', gB: 'fist', e: ['open', 'open'], m: 'laugh', t: HAIR.sway });
  draw('hiB', { ...SB, h: [342, 194, 15, 1.03, -.1], A: [228, 218, 238, 146, 192, 1.1], B: HIP_B, gA: 'open', gB: 'fist', e: ['happy', 'happy'], m: 'laugh', t: HAIR.sway });
  // ---- shows you something on the page beside her
  draw('showA', { ...SA, h: [296, 192, -10, 1.02, -.55], n: [308, 232], A: [226, 282, 146, 262, 100, 1.1], B: HIP_B, gA: 'point', gB: 'fist', e: ['open', 'open'], l: [-2, .4], m: 'grin', t: HAIR.left });
  draw('showB', { ...SA, h: [310, 190, 8, 1.02, .15], n: [312, 232], A: [230, 288, 152, 280, 92, 1.1], B: [414, 306, 470, 268, -132, 1.05], gA: 'palm', gB: 'palm', e: ['open', 'open'], l: [0, 0], m: 'smile', t: HAIR.rest });
  // ---- dances
  const BOP = { ...GYM, gA: 'fist', gB: 'open' };
  draw('bopA', { ...BOP, h: [298, 204, -16, 1, -.25], n: [306, 246], s: [270, 252, 338, 264], w: [306, 316, 338, 314], p: [300, 368, 368, 354], A: [214, 268, 252, 200, -156, 1], B: [398, 316, 452, 352, -52, 1], L: [250, 486, 262, 606, -.8, 0], R: [408, 470, 390, 594, .8, -14], e: ['shut', 'shut'], m: 'grin', t: HAIR.left });
  draw('bopB', { ...BOP, h: [320, 220, 0, 1, 0], n: [320, 258], s: [286, 272, 354, 272], w: [304, 330, 336, 330], p: [286, 378, 354, 378], A: [238, 326, 286, 368, -60, 1], B: [402, 326, 354, 368, 60, 1], gB: 'fist', L: [236, 492, 262, 606, -.8, 0], R: [404, 492, 390, 606, .8, 0], e: ['calm', 'calm'], m: 'smile', t: HAIR.limp });
  draw('bopC', { ...BOP, h: [342, 204, 16, 1, .25], n: [334, 246], s: [302, 264, 370, 252], w: [302, 314, 334, 316], p: [272, 354, 340, 368], A: [242, 316, 188, 352, 52, 1], B: [426, 268, 388, 200, 156, 1], gA: 'open', gB: 'fist', L: [232, 470, 250, 594, -.8, 14], R: [390, 486, 378, 606, .8, 0], e: ['shut', 'shut'], m: 'grin', t: HAIR.right });
  draw('bopD', { ...BOP, h: [322, 182, 4, 1.05, .1], n: [322, 228], s: [288, 240, 356, 240], A: [232, 226, 214, 158, 166, 1.1], B: [412, 226, 430, 158, -166, 1.1], gA: 'peace', gB: 'peace', e: ['open', 'shut'], m: 'fang', t: HAIR.up });
  // ---- sits on one of the computers, feet off the ground
  const PERCH = ['legR', 'torso', 'skirt', 'legL', 'armB', 'head', 'armA'];
  draw('sitA', { raw: 1, seat: 1, h: [306, 116, -8, 1, -.3], n: [316, 158], s: [288, 176, 346, 168], w: [308, 234, 336, 232], p: [290, 284, 350, 286], wd: [.86, 1, .86], A: [240, 236, 226, 304, 6, 1], B: [392, 232, 408, 304, -8, 1], gA: 'relax', gB: 'relax', L: [262, 372, 272, 486, -.9, 0], R: [340, 376, 334, 494, .5, 0], t: HAIR.rest, fin: 0, z: PERCH });
  draw('sitB', { h: [330, 114, 10, 1, .2], n: [324, 158], L: [262, 372, 246, 482, -.9, -16], R: [340, 376, 362, 490, .7, 14], t: HAIR.sway }, 'sitA');

  // these lean the other way, so the busy arm is the black one and shows against the red mane: the same drawings seen in a mirror
  const swap = a => [a[2], a[3], a[0], a[1]].map((v, i) => i % 2 ? v : 640 - v), mirror = o => ({ ...o, h: [640 - o.h[0], o.h[1], -o.h[2], o.h[3], -o.h[4]], n: [640 - o.n[0], o.n[1]], s: swap(o.s), w: swap(o.w), p: swap(o.p), A: o.B.map((v, i) => i === 0 || i === 2 ? 640 - v : i === 4 ? -v : v), B: o.A.map((v, i) => i === 0 || i === 2 ? 640 - v : i === 4 ? -v : v), gA: o.gB, gB: o.gA,
    L: o.R.map((v, i) => i === 0 || i === 2 ? 640 - v : i > 3 ? -v : v), R: o.L.map((v, i) => i === 0 || i === 2 ? 640 - v : i > 3 ? -v : v), l: [-o.l[0], o.l[1]], er: [o.er[1], o.er[0]], e: [o.e[1], o.e[0]], t: [-o.t[0], ...o.t.slice(1)], z: ['legR', 'torso', 'skirt', 'legL', 'head', 'armB', 'armA'] });
  for (const n of ['hearA', 'hearB', 'hearC']) D[n] = mirror(D[n]);

  // the poses were drawn with shorter legs. Everything below the hips is stretched here, once, floor and props included
  for (const k in D) { if (D[k].raw) continue; const o = D[k] = { ...D[k] }; for (const c of ['h', 'n', 's', 'w', 'p', 'A', 'B', 'L', 'R']) o[c] = o[c].map((v, i) => i === 1 || (i === 3 && c !== 'h') ? low(v) : v); o.h[1] += 8; }
  const LP = q => P(q).map(([x, y]) => [x, low(y)]);

  // ================================================================ effects
  const FX_KEYS = ['cable', 'cableK', 'bolt', 'rim', 'black', 'dark', 'green', 'red', 'blue', 'white', 'ink'];
  const off = (p, a = 1.7, b = 1.8) => p.map(([x, y]) => [x + a, y + b]);
  const put = (fx, k, p, b = '') => { fx['rim' + b].push(off(p)); fx[k + b].push(p); };
  const shard = (x, y, r, a, k = .42) => [[x + r * Math.cos(a), y + r * Math.sin(a)], [x + r * k * Math.cos(a + 1.9), y + r * k * Math.sin(a + 1.9)], [x - r * .7 * Math.cos(a), y - r * .7 * Math.sin(a)], [x + r * k * Math.cos(a - 1.7), y + r * k * Math.sin(a - 1.7)]];
  const quad = (x, y, w, h, s = 0) => [[x + s, y], [x + w + s, y], [x + w - s, y + h], [x - s, y + h]];
  const bolt = (x0, y0, x1, y1, n, amp, seed) => { const p = [], dx = x1 - x0, dy = y1 - y0, L = Math.hypot(dx, dy) || 1; for (let i = 0; i <= n; i++) { const k = i / n, j = i && i < n ? rnd(seed + i, amp / 2) : 0; p.push([x0 + dx * k - dy / L * j, y0 + dy * k + dx / L * j]); } return p; };
  // jagged crack that thickens as it travels
  const crack = (x0, y0, x1, y1, n, amp, w0, w1, seed) => { const c = bolt(x0, y0, x1, y1, n, amp, seed), a = [], b = [], L = Math.hypot(x1 - x0, y1 - y0) || 1, nx = -(y1 - y0) / L, ny = (x1 - x0) / L; c.forEach(([x, y], i) => { const w = i === n ? .3 : lerp(w0, w1, Math.pow(i / n, 1.6)) * (.6 + .8 * hash(seed + i * 5)); a.push([x + nx * w, y + ny * w]); b.push([x - nx * w, y - ny * w]); }); return [...a, ...b.reverse()]; };
  // crescent slash
  const slash = (x, y, R, a0, a1, w, sq = 1) => { const o = [], q = []; for (let i = 0; i <= 14; i++) { const k = i / 14, a = lerp(a0, a1, k), t = w * Math.sin(Math.PI * Math.pow(k, .7)); o.push([x + (R + t) * Math.cos(a), y + (R + t) * Math.sin(a) * sq]); q.push([x + R * Math.cos(a), y + R * Math.sin(a) * sq]); } return [...o, ...q.reverse()]; };
  const zed = (x, y, s, a) => { const c = Math.cos(a), q = Math.sin(a); return P('-1,-1 1,-1 1,-.55 -.25,.55 1,.55 1,1 -1,1 -1,.55 .25,-.55 -1,-.55').map(([u, v]) => [x + s * (u * c - v * q), y + s * (u * q + v * c)]); };
  // torn scanlines across the hair
  function strips(fx, [x, y], n, seed, w = 1) { for (let i = 0; i < n; i++) { const s = seed * 31 + i * 7; let yy = y - 105 + (hash(s + 8) > .7 ? 420 : 190) * hash(s), h0 = 2 + 9 * hash(s + 1) ** 2, col = hash(s + 2) > .45 ? 'green' : 'dark', h = h0; if (Math.abs(yy - y - 6) < 40) yy += yy > y + 6 ? 48 : -56; let xx = x + rnd(s + 3, 190);
    for (let k = 0, m = 1 + Math.floor(3 * hash(s + 4)); k < m; k++) { const L = (26 + 120 * hash(s + 5 + k)) * w; fx[col].push(quad(xx - L / 2, yy + rnd(s + k * 3, 2.4), L, h * (.5 + hash(s + 9 + k)))); xx += L * .8 * (hash(s) > .5 ? 1 : -1); } } }
  function panel(fx, x, y, w, h, s, seed, f, lines) { const j = hash(seed + Math.floor(f / 5)) > .86 ? rnd(f, 7) : 0; x += j; put(fx, 'black', quad(x, y, w, h, s));
    for (let i = 0; i < lines; i++) { const row = i + Math.floor(f / 5), len = w * (.2 + .6 * hash(seed + row)) * (i === lines - 1 ? (f % 5) / 5 : 1); fx[row % 4 === 1 ? 'red' : 'green'].push(quad(x + 6, y + 6 + i * 8, Math.max(2, len), 3)); } }
  // a page or panel cut from black paper: centre, size, angle. rows of text scroll with `roll`; hot marks one line; ok turns it green with a tick
  const turnBy = (x, y, a) => { const c = Math.cos(a), n = Math.sin(a); return ([u, v]) => [x + u * c - v * n, y + u * n + v * c]; };
  function page(fx, x, y, w, h, a, seed, { b = '', roll = 0, hot = -1, ok = 0, lean = 0, pic = 0, size = 1 } = {}) { const T = turnBy(x, y, a), Z = l => l.map(([u, v]) => T([(u + v * lean) * size, v * size])), q = (u, v, ww, hh) => Z([[u, v], [u + ww, v], [u + ww, v + hh], [u, v + hh]]), W = w / 2, H = h / 2;
    put(fx, ok ? 'green' : 'black', Z([[-W, -H + 3], [-W + 8, -H], [W, -H - 2], [W + 2, H - 9], [W - 9, H + 1], [-W + 2, H]]), b); if (ok) { fx['ink' + b].push(Z(P('-24,2 -14,-8 -4,4 18,-26 29,-17 -2,24').map(([u, v]) => [u * w / 90, v * w / 90]))); return; }
    fx['green' + b].push(q(-W, -H + 2, w, 5)); const rows = Math.floor((h - 26) / 11), top = pic ? 3 : 0; if (pic) { fx['green' + b].push(q(-W + 8, -H + 14, 26, 24)); fx['ink' + b].push(q(-W + 13, -H + 19, 16, 14)); }
    for (let i = 0; i < rows; i++) { const n = i + roll, x0 = i < top ? 42 : 8 + 9 * (hash(seed + n * 3.7) > .7 ? 1 : 0), L = (w - x0 - 12) * (.35 + .65 * hash(seed + n)); fx[(i === hot ? 'white' : hash(seed + n * 1.9) > .82 ? 'red' : 'green') + b].push(q(-W + x0, -H + 15 + i * 11, L, i === hot ? 5 : 3.6)); } }
  const lens = (fx, [x, y], r, [lx, ly]) => { fx.cableK.push(disc(x, y, r, 18).concat([[x + r, y]])); fx.black.push(disc(x, y, r - 2, 18)); fx.green.push(disc(x, y, r * .74, 18)); fx.ink.push(); fx.blue.push(disc(x + lx, y + ly, r * .56, 16)); fx.white.push(disc(x + lx * 1.4, y + ly * 1.4, r * .25, 10)); };
  const whip = (fx, k, [x0, y0], [x1, y1], seed, w = 5) => fx[k].push(crack(x0, y0, x1, y1, 5, 60, w, w * .6, seed)); // the zigzag stick arm
  const glint = (fx, [x, y], j) => { if (j < 0 || j > 7 || j === 4) return; const L = [30, 120, 190, 210, 0, 210, 150, 60][j], w = j < 3 ? 5 : 3; for (const [a, l] of [[-.62, 1], [-.62 + Math.PI, .8], [.95, .42], [.95 + Math.PI, .36]]) { const c = Math.cos(a), n = Math.sin(a), s = j > 4 ? L * l * .45 : 8; put(fx, 'green', [[x + c * s - n * w, y + n * s + c * w], [x + c * L * l, y + n * L * l], [x + c * s + n * w, y + n * s - c * w]]); } }; // the spear of light when she winks
  const weight = (fx, [x, y], a, k = 1) => { const T = turnBy(x, y, a), q = (u, v, w, h) => [[u, v + 2], [u + w, v], [u + w - 1, v + h], [u + 1, v + h - 2]].map(([p, r]) => T([p * k, r * k])); fx.ink.push(q(-26, -3, 52, 6)); for (const d of [-1, 1]) { put(fx, 'green', q(d < 0 ? -34 : 20, -17, 14, 34)); put(fx, 'green', q(d < 0 ? -43 : 34, -10, 9, 20)); } };
  const SIGN = [['0,4 40,0 60,16 62,48 44,66 2,64', '19,18 36,17 43,26 43,43 34,49 18,48'], ['6,8 30,0 58,6 64,36 52,62 20,68 0,50 -2,22', '22,20 40,18 45,34 39,48 24,50 18,36'], ['0,2 18,0 42,34 40,4 60,0 62,66 46,68 19,32 20,64 2,68'], ['0,0 58,3 56,19 20,18 20,27 46,28 45,41 20,41 20,50 60,48 58,66 2,68']].map(l => l.map(q => P(q)));
  function done(fx, y, { drop = [0, 0, 0, 0], tilt = 0, white = -1, tear = 0, seed = 0 } = {}) { const T = turnBy(320, y, tilt), sl = ([a, b]) => tear ? [a + (hash(Math.floor(b / 9) * 3.1 + seed) > .5 ? rnd(Math.floor(b / 9) + seed * 7, 46 * tear) : 0), b] : [a, b], D = l => dense(l).map(v => sl(T(v)));
    if (drop.every(d => d === 0)) put(fx, 'black', D(P('-166,-44 -60,-52 40,-46 172,-54 164,42 60,50 -70,44 -174,50')));
    SIGN.forEach((l, i) => { if (drop[i] == null) return; const at = ([u, v]) => [-152 + i * 80 + u, -34 + v + drop[i] + (i % 2 ? 3 : -2)]; const long = drop[i] < 0 ? 1.5 : 1; put(fx, i === white ? 'white' : 'green', D(l[0].map(([u, v]) => at([u, v * long])))); if (l[1]) fx.ink.push(D(l[1].map(([u, v]) => at([u, v * long])))); }); }
  function bar(fx, x, y, n, p, f, indeterminate) { const edge = Math.floor(p * n + 1e-6);
    for (let i = 0; i < n; i++) { const on = indeterminate ? ((i - Math.floor(f / 2) % n + n) % n) < 4 : i < edge, hot = !indeterminate && i === edge && f % 8 < 4, q = quad(x + i * 14, y + (i % 2 ? 1.5 : 0) - (on && Math.floor(f / 2) % n === i ? 4 : 0), 10.5, 13, 2.2); put(fx, on || hot ? (i % 4 === 3 ? 'red' : 'green') : 'black', q); } }

  // one of the connected computers, as she sees them: x is its left edge
  function machine(fx, x, f, live) { const m = l => l.map(([a, b]) => [a + x + 66, b]); put(fx, 'black', m(P('-66,344 88,334 94,686 -72,686')), 'B'); fx[(live ? 'green' : 'dark') + 'B'].push(m(P('-66,344 88,334 88,341 -66,351')), m(P('-52,366 66,360 67,364 -52,370')));
    for (let r = 0; r < 4; r++) for (let i = 0; i < 6; i++) { const on = live && hash(r * 7 + i + Math.floor(f / 6) * 3.3) > .35; fx[(on ? (hash(r * 3 + i) > .5 ? 'green' : 'red') : 'dark') + 'B'].push(m(quad(-50 + i * 19, 516 + r * 17, 11, 7))); }
    for (let i = 0; i < 5; i++) fx.darkB.push(m(quad(-50, 604 + i * 13, 118, 4))); fx[live ? 'greenB' : 'darkB'].push(m(P('-6,384 22,382 6,420 30,419 -14,484 0,436 -22,437'))); }

  const dense = p => { const o = []; for (let i = 0; i < p.length; i++) { const a = p[i], b = p[(i + 1) % p.length], n = Math.min(40, Math.floor(Math.hypot(b[0] - a[0], b[1] - a[1]) / 6)); o.push(a); for (let k = 1; k <= n; k++) o.push(mixP(a, b, k / (n + 1))); } return o; };

  // ================================================================ states
  // key: [drawing, ticks to move in, ticks to hold, ease, { act(p, j) }]. intro plays once when she enters the state.
  const EASE = { io: smooth, in: x => Math.pow(x, 2.2), out: x => 1 - Math.pow(1 - x, 2.6), lin: x => x, cut: () => 1,
    snap: x => x < .22 ? -.07 * Math.sin(Math.PI * x / .44) : (x = (x - .22) / .78, 1 + 2.5 * Math.pow(x - 1, 3) + 1.5 * Math.pow(x - 1, 2)) };
  // Moves. In the GIFs she holds dead still, then goes through a handful of completely different drawings, two ticks each, and slams into the next hold.
  // Each step: [0 = old pose, 1 = new pose, what happens to the silhouette, how much, face]
  const MOVE = {
    glitch: [[0, 'slice', .45], [0, 'slice', 1.1, { e: 'blank' }], [1, 'slice', 1, { e: 'giant', size: 1.45 }], [1, 'slice', .35, { e: 'hollow' }]],
    streak: [[0, 'twist', .5, { e: 'shut' }], [0, 'twist', 1.5, { e: 'shut' }], [0, 'streak', .2], [0, 'streak', .06], [1, 'gone', 0], [1, 'streak', .07], [1, 'streak', .28], [1, 'twist', -1, { e: 'four', size: 2.1 }], [1, 'twist', -.25, { e: 'giant', size: 1.55 }]], // swirls shut, becomes a line, opens again
    dash: [[0, 'comet', .45], [1, 'comet', 1], [1, 'comet', .4]],
    flick: [[0, 'comet', .3], [1, 'comet', .5]],
  };
  const S = {};
  const body = (p, x, y, k = .5) => { const m = (a, f = 1) => a.map((v, i) => i % 2 ? v + y * f : v + x * f), q = a => [a[0] + x, a[1] + y, a[2] + x, a[3] + y, a[4], a[5]]; p.h = [p.h[0] + x * 1.1, p.h[1] + y, ...p.h.slice(2)]; p.n = m(p.n); p.s = m(p.s); p.w = m(p.w, .8); p.p = m(p.p, k); p.A = q(p.A); p.B = q(p.B); }; // moves everything above the legs
  const hop = (j, a, n) => j > a && j < a + n ? Math.sin(Math.PI * (j - a) / n) : 0; // one there-and-back beat
  const grip = ([x, y], a) => [x - 15 * Math.sin(a * RAD), y + 15 * Math.cos(a * RAD)]; // the middle of a closed hand
  const blink = (...at) => (p, j) => { if (at.some(b => j >= b && j < b + 3)) p.e = ['calm', 'calm']; };
  const level = (f, N, i) => Math.pow(Math.abs(Math.sin(TAU * (f / N * 6 + i * .137))), 1.6) * (.5 + .5 * hash(i + Math.floor(f / 5)));
  const fang = (p, j, ...at) => { if (at.some(b => j >= b && j < b + 7)) p.m = 'fang'; }; // the mouth flicks while everything else holds still
  const tap = (p, j, arm, d = 16) => { if (j % 26 > 15) return;  const q = Math.floor(j / 2) % 2; p[arm][3] += q ? -d : 3; p[arm][2] += rnd(Math.floor(j / 2) + (arm === 'A' ? 0 : 7), 8); };
  S.idle = { label: 'Idle', still: 30, loop: [ // holds, then breaks into somebody else's pose
    ['idleA', 8, 112, 'cut', { via: MOVE.glitch, act: (p, j) => { blink(22, 84)(p, j); fang(p, j, 66, 98); if (j >= 34) p.l = [1.8, 0]; if (j >= 36) { p.h[4] += .5; p.h[2] += 6; p.m = 'shard'; } if (j >= 48) { p.l = [-.6, 0]; p.h[4] -= .5; p.h[2] -= 6; p.m = 'smile'; } } }],
    ['idleX', 8, 20, 'cut', { via: MOVE.glitch, act: (p, j) => { if (j < 4) p.h[3] *= 1.15; if (j > 10) p.e = ['open', 'open']; p.m = j % 8 < 5 ? 'laugh' : 'fang'; } }],
    ['idleB', 8, 92, 'cut', { via: MOVE.glitch, act: (p, j) => { blink(12)(p, j); blink(66)(p, j); fang(p, j, 74); if (j >= 24 && j < 40) { p.e = ['open', 'shut']; p.m = 'grin'; } p.R[5] = j > 8 && j < 20 && j % 6 < 3 ? 12 : 0; } }],
    ['idleU', 18, 26, 'cut', { via: MOVE.streak, act: (p, j) => { blink(4)(p, j); if (j >= 8 && j < 20) p.A[4] += Math.floor(j / 4) % 2 ? 16 : -10; if (j > 20) p.m = 'smile'; } }],
    ['idleC', 18, 64, 'cut', { via: MOVE.streak, act: (p, j) => { blink(12, 40)(p, j); fang(p, j, 24); } }]],
    fx(fx, f, p, at, rig, k, j) { if (k === 2 && j >= 32) glint(fx, at.eye, (j - 32) >> 1); } };
  S.connected = { label: 'Plugged in', still: 24, intro: [
    ['cordA', 8, 12, 'cut', { via: MOVE.glitch, act: (p, j) => { if (j > 6) { p.l = [-2, 2]; p.e = ['open', 'open']; } } }], ['cordB', 4, 7, 'out'],
    ['cordC', 4, 7, 'cut', { via: MOVE.flick }], ['cordD', 4, 18, 'cut', { via: MOVE.flick, act: (p, j) => { p.boil = j < 10 ? j >> 1 : null; if (j < 10) p.t = HAIR.bristle; p.e = j % 4 < 2 && j < 8 ? ['giant', 'giant'] : ['wide', 'wide']; if (j > 9) p.e = ['happy', 'happy']; } }]], loop: [
    ['cordE', 8, 62, 'cut', { via: MOVE.glitch, act: (p, j) => { blink(18, 44)(p, j); if (j > 26 && j < 40) { p.l = [-2, 2.4]; p.h[2] -= 8; p.h[4] -= .4; } p.A[4] += j > 26 && j < 40 ? (Math.floor(j / 3) % 2 ? -14 : 0) : 0; } }], // drums her fingers on the lid
    ['cordF', 4, 38, 'cut', { via: MOVE.flick, act: (p, j) => { p.m = j < 24 ? 'fang' : 'grin'; if (j > 28) p.e = ['open', 'open']; } }]],
    fx(fx, f, p, at, rig, k, j, intro) { const live = !intro || k > 2 || (k === 2 && j >= 5), q = Math.floor(f / 2), hit = intro && k === 3; // a host box beside her. The cable goes into that, never into her
      put(fx, 'black', P('-66,344 88,334 94,686 -72,686'), 'B'); fx[(live ? 'green' : 'dark') + 'B'].push(P('-66,344 88,334 88,341 -66,351'), P('-52,366 66,360 67,364 -52,370')); for (let r = 0; r < 4; r++) for (let i = 0; i < 6; i++) { const on = live && hash(r * 7 + i + Math.floor(f / 6) * 3.3) > .35; fx[(on ? (hash(r * 3 + i) > .8 ? 'red' : 'green') : 'dark') + 'B'].push(quad(-50 + i * 13, 516 + r * 17, 8, 6)); }
      for (let i = 0; i < 5; i++) fx['dark' + 'B'].push(quad(-50, 604 + i * 13, 118, 4)); if (live) { fx.greenB.push(P('-6,384 22,382 6,420 30,419 -14,484 0,436 -22,437')); } else fx.darkB.push(P('-6,384 22,382 6,420 30,419 -14,484 0,436 -22,437')); // a bolt lights up on the front
      put(fx, 'dark', P('74,396 92,395 93,434 75,435'), 'B'); const held = !live, [gx, gy] = at.gripA, x = held ? gx : 104, y = held ? gy : 415, bend = held ? 120 : 60, pts = []; const P0 = held ? [x + 6, y + 16] : [x + 22, y], P1 = held ? [x + 10, y + bend] : [x + 66, y + 10], P2 = held ? [x - 10, 668] : [x + 34, 668], P3 = [x + 120, 682]; for (let i = 0; i <= 12; i++) { const u = i / 12, v = 1 - u; pts.push([0, 1].map(c => v * v * v * P0[c] + 3 * v * v * u * P1[c] + 3 * v * u * u * P2[c] + u * u * u * P3[c])); } pts.push([560, 684], [760, 680]); fx.cableB.push(pts);
      const T = held ? turnBy(x, y, -.1) : turnBy(x, y, -Math.PI / 2), z = held ? '' : 'B', q4 = (a, b, w, h) => [[a, b], [a + w, b], [a + w, b + h], [a, b + h]].map(T); put(fx, 'green', q4(-10, -14, 20, 30), z); fx['white' + z].push(q4(-7, -27, 4, 13), q4(3, -27, 4, 13));
      if (live) for (let i = 0; i < 4; i++) { const u = (i / 4 + f / 96) % 1, n = (1 - u) * (pts.length - 1), a = pts[Math.floor(n)], b = pts[Math.min(pts.length - 1, Math.floor(n) + 1)], c = mixP(a, b, n % 1); fx.whiteB.push(disc(c[0], c[1], 5, 4)); } // power running along it
      if (hit && j < 14) { for (let i = 0; i < 7; i++) { const a = -1.2 + 2.4 * hash(q * 5 + i), L = 50 + 90 * hash(q + i * 3); put(fx, i % 2 ? 'green' : 'white', crack(100, 415, 100 + L * Math.cos(a), 415 + L * Math.sin(a), 5, 30, .8, 3.4, q * 9 + i)); } }
      if (!intro && k === 1) glint(fx, at.eye, (j - 6) >> 1); } };
  S.listening = { label: 'Listening', still: 26, loop: [
    ['hearA', 10, 30, 'io', { act: (p, j) => { blink(18)(p, j); const b = hop(j, 6, 20); body(p, -20 * b, 6 * b, .3); p.h[2] -= 6 * b; } }], ['hearB', 10, 36, 'snap', { act: (p, j) => { const b = Math.sin(j * .52); p.h[1] += 3 * b; p.h[2] += 3 * b; } }], ['hearC', 12, 28, 'io', { act: (p, j) => { const b = Math.max(0, Math.sin(j * .45)); p.h[1] += 6 * b; p.h[2] += 5 * b; } }]],
    fx(fx, f, p, at, rig) { for (let i = 0; i < 7; i++) { const h = 8 + 74 * level(f, rig.N, i) * (1 - i * .08); put(fx, i % 3 === 2 ? 'red' : 'green', quad(44 - i * 15, 214 - h / 2, 8, h, 1.5)); } } };
  S.thinking = { label: 'Thinking', still: 80, loop: [ // research: pages everywhere, pull one, go over it, find it
    ['findA', 6, 44, 'cut', { via: MOVE.dash, act: (p, j) => { p.l = [[-1.8, -2.6], [1.8, -2.4], [2.4, .4], [-2, -.6]][Math.floor(j / 11) % 4]; blink(20)(p, j); if (j > 24) p.m = 'zig'; } }],
    ['findB', 4, 46, 'cut', { via: MOVE.flick, act: (p, j) => { p.l = [-2.6 + 4 * ((j % 12) / 11), .4 + Math.min(2.2, Math.floor(j / 12) * .8)]; if (j > 34) { p.e = ['half', 'half']; p.m = 'flat'; } } }],
    ['findC', 8, 44, 'cut', { via: MOVE.glitch, act: (p, j) => { const s = Math.floor(j / 8); p.h[0] += [0, -6, 4, -8, -8, -8][s] || 0; p.h[1] += [0, 5, 9, 3, 3, 3][s] || 0; p.l = [-1.4, 1 + (s % 3) * .7]; p.m = j < 30 ? 'oh' : 'grin'; } }],
    ['findD', 4, 38, 'cut', { via: MOVE.flick, act: (p, j) => { if (j < 6) p.e = ['giant', 'giant']; if (j > 20) p.e = ['happy', 'happy']; p.m = j < 20 ? 'laugh' : 'fang'; } }]],
    fx(fx, f, p, at, rig, k, j) { const q = Math.floor(f / 2), N = rig.N, [hx, hy] = [320, 190], hold = [at.gripA[0] - 54, at.gripA[1] - 24]; // pages circle her while she ponders, and wait in a stack while she reads
      for (let i = 0; i < 6; i++) { const a = TAU * (Math.floor(f / 6) * 6 / N + i / 6), front = Math.sin(a) > 0, near = .62 + .2 * Math.sin(a); if (k === 1 && i === 2 && j < 60) continue; page(fx, hx + 290 * Math.cos(a), 250 + 96 * Math.sin(a) + 26 * Math.sin(i * 2.4), 66, 82, .14 * Math.sin(a * 2 + i), 30 + i * 5, { b: front && Math.abs(Math.cos(a)) > .72 ? '' : 'B', size: near, lean: -.12 * Math.cos(a), roll: Math.floor(f / 12) + i }); }
      if (k === 1) { const pull = j < 4 ? 1 : 0, c = pull ? [hold[0] - 60, hold[1] - 90] : hold; if (j < 6) whip(fx, 'black', at.A, c, q); page(fx, c[0], c[1], 108, 136, pull ? .5 : -.06, 71, { hot: Math.floor(j / 6) % 9, pic: 1 }); }
      if (k === 2) { const n = Math.floor(j / 8), t = j % 8; page(fx, hold[0], hold[1], 108, 136, -.06 + (t < 2 ? .1 : 0), 71 + Math.min(n, 3) * 9, { hot: n >= 3 ? 5 : -1, pic: n % 2 }); if (t < 4 && n > 0 && n < 4) page(fx, hold[0] - 50 - t * 34, hold[1] - 30 + t * 26, 108, 136, -.3 - t * .3, 62 + n * 9, { size: .8 }); // flips through pages
        const L = [at.eye[0] - 34, at.eye[1] + 4]; if (j >= 4) fx.cableK.push([[L[0] + 20, L[1] + 23], [at.gripB[0] + 3, at.gripB[1] + 8]]); if (j >= 4) lens(fx, L, 30, [-5 + 6 * ((j % 16) / 15), 5]); }
      if (k === 3) { const c = [at.gripA[0] - 48, at.gripA[1] - 52]; page(fx, c[0], c[1], 96, 118, -.12 + (j < 4 ? .3 : 0), 98, { ok: 1, size: j < 4 ? 1.3 : 1 }); if (j < 16) for (let i = 0; i < 9; i++) { const a = TAU * i / 9 + .2, r = 78 + j * 3.4; put(fx, i % 3 ? 'green' : 'white', shard(c[0] + r * Math.cos(a), c[1] + r * Math.sin(a), 13 - j * .6, a, .22)); } } } };
  S.asking = { label: 'Asking permission', calm: 1, still: 30, loop: [ // deliberately calm: this sits beside the consent screen
    ['askA', 16, 64, 'io', { act: (p, j) => { blink(26, 54)(p, j); const b = smooth((j - 20) / 10) - smooth((j - 48) / 10); p.h[2] += 9 * b; p.A[2] -= 16 * b; p.A[0] -= 7 * b; } }], ['askB', 16, 52, 'io', { act: (p, j) => { blink(30)(p, j); if (j > 12) p.m = 'smile'; } }]],
    fx(fx, f, p, at, rig) { const [hx, hy] = at.A, x = hx - 50, y = hy - 42 + 2 * Math.sin(TAU * Math.floor(f / 3) * 3 / rig.N * 2); // a padlock, offered and not taken
      put(fx, 'green', quad(x, y, 44, 35, -2)); fx.cableK.push([[x + 10, y], [x + 10, y - 15], [x + 15, y - 23], [x + 29, y - 23], [x + 34, y - 15], [x + 34, y]]); for (let i = 0; i < 3; i++) fx.ink.push([[x + 7 + i * 11, y + 24], [x + 13 + i * 11, y + 23], [x + 15 + i * 11, y + 38], [x + 6 + i * 11, y + 38]]); fx.ink.push(P('-4,-6 4,-6 5,0 2.4,3 4,11 -4,11 -2.4,3 -5,0').map(([a, b]) => [x + 22 + a * .9, y + 12 + b * .9])); } };
  S.working = { label: 'Working', still: 20, loop: [
    ['deskA', 8, 46, 'cut', { via: MOVE.glitch, act: (p, j) => { tap(p, j, 'A'); tap(p, j + 2, 'B'); blink(26)(p, j); p.h[1] += Math.floor(j / 4) % 2 ? 2 : 0; if (j > 30) p.l = [2, .6]; } }],
    ['deskB', 4, 32, 'cut', { via: MOVE.flick, act: (p, j) => { const s = j < 6 ? 0 : j < 10 ? 34 : j < 18 ? -26 : 0; p.B[2] += s; p.B[4] += s * .5; p.m = j < 10 ? 'flat' : 'grin'; } }],
    ['deskC', 6, 40, 'cut', { via: MOVE.dash, act: (p, j) => { p.A[3] += [-26, -12, 2, 16, 26][Math.floor(j / 8)] || 0; p.l = [-2.4 + 1.6 * ((j % 8) / 7), .2 + .3 * Math.floor(j / 8)]; if (j > 32) p.e = ['open', 'open']; } }],
    ['deskD', 3, 4, 'out'], ['deskE', 4, 22, 'cut', { via: MOVE.flick, act: (p, j) => { if (j > 8) p.e = ['happy', 'happy']; p.m = j < 12 ? 'laugh' : 'grin'; } }]],
    fx(fx, f, p, at, rig, k, j) { const fresh = k > 3 ? 1 : 0, roll = Math.floor(f / 4), cutIn = k === 4 && j < 8, sh = i => cutIn ? rnd(j * 3 + i, 40) : 0, wind = k === 3 ? 26 : 0, sd = i => 11 + i * 17 + (cutIn ? Math.floor(j / 2) * 5 : 0);
      page(fx, 38 + sh(1) + wind, 292, 168, 124, -.05, sd(1), { b: 'B', roll: k === 0 || k > 2 ? roll : 0, hot: k === 2 ? 2 + Math.floor(j / 8) : -1, lean: -.1 }); page(fx, 22 + sh(2) + wind, 420, 128, 86, .05, sd(2), { b: 'B', roll: Math.floor(f / 24), lean: .08, pic: 1 });
      const sw = k === 1 ? (j < 10 ? 0 : j < 14 ? (j - 9) * 70 : j < 18 ? -(18 - j) * 24 : 0) : 0; if (!(k === 1 && j >= 14 && j < 16)) page(fx, 600 + sh(3) - wind + sw, 296 - Math.abs(sw) * .1, 158, 130, .06 + sw * .002, sd(3) + (k > 1 || (k === 1 && j > 13) ? 40 : 0), { b: 'B', roll: k === 0 ? Math.floor(f / 12) : 0, lean: .1, pic: k > 1 || (k === 1 && j > 13) ? 0 : 1 });
      page(fx, 612 + sh(4) - wind, 424, 120, 82, -.05, sd(4), { b: 'B', roll: Math.floor(f / 32), lean: -.08 }); if (k === 1 && j >= 9 && j < 14) whip(fx, 'red', at.B, [at.B[0] + 90, at.B[1] - 20], j, 4); } };
  S.training = { label: 'Training', progress: true, still: 34, loop: [ // a workout inside the loading ring: left, right, together, up
    ['gymA', 2, 20, 'out', { act: blink(8) }], ['gymB', 2, 18, 'out'], ['gymA', 2, 8, 'out'], ['gymC', 2, 18, 'out'],
    ['gymB', 2, 10, 'out'], ['gymC', 2, 10, 'out'], ['gymD', 2, 22, 'out', { act: (p, j) => { const q = j >> 1; p.A[3] += rnd(q, 5); p.B[3] += rnd(q + 4, 5); p.h[0] += rnd(q + 9, 2); if (j > 12) p.e = ['half', 'half']; } }],
    ['gymE', 4, 28, 'cut', { via: MOVE.flick, act: (p, j) => { if (j < 6) p.e = ['wide', 'wide']; const d = j > 8 ? 7 * (Math.floor(j / 5) % 2) : 0; body(p, 0, d); } }]],
    fx(fx, f, p, at, rig, k, j) { const n = 28, q = Math.floor(f / 2), edge = p == null ? -1 : Math.ceil(p * n - 1e-6) - 1, on = i => p == null ? ((i - (q >> 1) + n * 40) % n) < 8 : i <= edge, flash = k === 7 && j < 8; // the ring fills with real progress, and jumps on every rep
      for (let i = 0; i < n; i++) { const a = -Math.PI / 2 + TAU * i / n, o = on(i), r = 1 + (o && flash ? .035 * (1 - j / 8) + (i % 2 ? .02 : 0) : 0), s = shard(320 + 345 * r * Math.cos(a), 275 + 398 * r * Math.sin(a), o ? (i === edge && f % 12 < 6 ? 28 : 21) : 13, a + Math.PI / 2 + .3); put(fx, o ? (flash && j < 4 ? 'white' : i % 3 ? 'green' : 'red') : 'dark', s, 'B'); }
      for (const [g, w, d] of [[at.gripA, at.A, 1], [at.gripB, at.B, -1]]) weight(fx, g, k === 6 ? d * .12 : 0);
      if (k === 6) for (let i = 0; i < 3; i++) { const u = ((j + i * 5) % 14) / 14; fx.white.push(shard(at.head[0] + (i - 1) * 62 + (i - 1) * 22 * u, at.head[1] - 30 + 70 * u, 7, 1.3, .35)); } } };
  S.success = { label: 'Done', still: 34, intro: [
    ['doneA', 8, 9, 'cut', { via: MOVE.glitch }], ['doneB', 3, 25, 'out', { act: (p, j) => { const s = Math.floor(j / 4) % 2 ? 1 : -1; if (j > 6) { p.A[3] += 12 * s; p.B[3] -= 12 * s; } if (j < 5) { p.h[1] += 12; p.e = ['shut', 'shut']; p.m = 'zig'; } } }]], loop: [ // dusts off her hands
    ['doneC', 4, 40, 'cut', { via: MOVE.flick, act: (p, j) => { const d = Math.floor(j / 5) % 2 && j < 30; p.A[3] += d ? -12 : 0; p.h[1] += d ? 3 : 0; if (j > 30) p.e = ['open', 'open']; } }],
    ['doneD', 6, 34, 'cut', { via: MOVE.dash, act: (p, j) => { const d = j < 25 && Math.floor(j / 5) % 2; body(p, d ? 9 : 0, d ? 5 : 0); p.h[2] += d ? 8 : 0; p.m = d ? 'laugh' : 'fang'; } }],
    ['doneE', 8, 24, 'cut', { via: MOVE.glitch, act: (p, j) => { if (j > 10) p.e = ['happy', 'happy']; } }]],
    fx(fx, f, p, at, rig, k, j, intro) { const N = rig.N; for (let i = 0; i < 34; i++) { const u = (f / N + hash(i)) % 1, x = -60 + 760 * hash(i * 3.3) + 14 * Math.sin(TAU * (f / N * 2 + hash(i))), y = -140 + 800 * u; put(fx, ['green', 'red', 'white'][i % 3], shard(x, y, 4 + 8 * hash(i * 7), TAU * (hash(i) + f / N * (i % 2 ? 3 : -3))), 'B'); }
      const y = -86; if (intro && k === 0) { const n = Math.floor((j - 8) / 2); if (n >= 0) done(fx, y, { drop: [0, 1, 2, 3].map(i => i <= n ? (i === n ? -26 : 0) : null), white: n }); return; } // D, O, N, E
      if (intro && k === 1) { done(fx, y, j < 4 ? { drop: [0, 1, 2, 3].map(i => i < 2 + j ? 0 : -26), white: 3, tear: .5, seed: j } : { tilt: j < 6 ? .05 : j < 8 ? -.03 : 0, tear: j < 8 ? .35 : 0, seed: j }); if (j < 10) for (let i = 0; i < 12; i++) { const d = i % 2 ? 1 : -1, r = 180 + j * 12 + 10 * hash(i); put(fx, i % 3 ? 'green' : 'red', shard(320 + d * r, y - 40 + 100 * hash(i * 3) + j * j * .5, 13 - j, d > 0 ? .2 : 2.9, .3)); } return; }
      const beat = k < 2 && Math.floor(j / 5) % 2; done(fx, y + (beat ? 4 : 0), { tilt: beat ? .02 : -.02, tear: k === 2 && j < 6 ? .5 : 0, seed: Math.floor(j / 2) }); if (k === 0) glint(fx, [at.eye[0], at.eye[1]], (j - 8) >> 1); } };
  S.error = { label: 'Confused', still: 24, loop: [
    ['huhA', 8, 32, 'io', { act: (p, j) => { const s = j > 8 && j < 34 ? Math.sin(j * 1.05) : 0; p.A = p.A.slice(); p.A[2] += 5 * s; p.A[3] += 4 * s; p.h[2] += 1.5 * s; body(p, 3 * s, j > 8 ? 9 * smooth((j - 8) / 6) : 0); blink(30)(p, j); } }],
    ['huhC', 2, 4, 'cut', { tear: .28 }], ['huhB', 6, 44, 'snap', { act: (p, j) => { blink(22)(p, j); if (j > 8 && j < 24) { const s = Math.sin((j - 8) * .8); p.h[0] += 11 * s; p.h[4] += .55 * s; p.h[2] += 4 * s; } body(p, 0, -7 * hop(j, 26, 16)); if (j > 26) { p.l = [-1.8, 0]; p.h[4] -= .5 * smooth((j - 26) / 6); p.m = 'wobble'; } } }], ['huhC', 2, 3, 'cut', { tear: .25 }]],
    fx(fx, f, p, at, rig, k) { const q = Math.floor(f / 2), hot = k % 2; if (hot) strips(fx, at.head, 6, q); const x = 560, y = 0 + 4 * Math.sin(TAU * f / rig.N * 2), t = hot ? 12 : 0, m = ([a, b]) => [x + a * 1.7 + (b > 10 && b < 22 ? t : 0), y + b * 1.7]; // the question mark tears too
      put(fx, 'green', P('0,8 6,0 20,0 27,8 26,20 15,27 14,36 7,36 8,23 18,16 18,10 9,8 7,13').map(m)); put(fx, 'green', quad(6, 42, 8, 8, 1).map(m)); } };
  S.sleeping = { label: 'Sleeping', still: 40, intro: [['napA', 9, 22, 'io', { act: (p, j) => { const b = Math.sin(Math.PI * Math.min(1, j / 20)); body(p, 0, -6 * b, .2); p.h[2] -= 6 * b; p.A[3] -= 8 * b; p.B[3] -= 8 * b; if (j > 16) p.m = 'flat'; } }], ['napT', 9, 6, 'io'], ['napB', 9, 1, 'in'], ['napC', 6, 14, 'out', { act: (p, j) => { const k = 1 - smooth(j / 13); p.h = [p.h[0] + 18 * k, p.h[1] - 34 * k, p.h[2] + 20 * k, ...p.h.slice(3)]; if (j < 6) p.e = ['calm', 'calm']; } }]], loop: [['napD', 36, 10, 'io'], ['napC', 40, 10, 'io', { act: (p, j) => { p.m = 'flat'; } }]], floor: 1,
    fx(fx, f, p, at, rig, k, j, intro) { if (intro) return; const [x, y] = at.head, e = Math.floor(f / 2) * 2; for (let i = 0; i < 3; i++) { const u = (e / rig.N + i / 3) % 1, s = (7 + 17 * u) * (u > .85 ? (1 - u) / .15 : 1); put(fx, i % 2 ? 'red' : 'green', zed(x - 74 - 62 * u + 14 * Math.sin(u * 7), y - 30 - 250 * u, s, -.2 + .35 * Math.sin(u * 7))); } } };

  // Getting about. The page moves her across the floor; these keep her feet in step with it (units per second in `pace`).
  const cycle = (names, move, hold) => names.map(n => [n, move, hold, 'lin']);
  S.walk = { label: 'Walking', calm: 1, still: 4, pace: 440, loop: cycle(['walkA', 'walkB', 'walkC', 'walkD', 'walkE', 'walkF', 'walkG', 'walkH'], 2, 1) };
  S.run = { label: 'Running', calm: 1, still: 2, pace: 1050, loop: cycle(['runA', 'runB', 'runC', 'runD'], 2, 2) };
  for (const n of ['walk', 'run']) { for (const [d] of S[n].loop) D[d + 'R'] = { ...mirror(D[d]), z: ['armA', 'legL', 'torso', 'skirt', 'legR', 'head', 'armB'] }; S[n + 'Right'] = { ...S[n], loop: S[n].loop.map(([d, ...x]) => [d + 'R', ...x]) }; }
  D.stopR = { ...mirror(D.stop), z: ['armA', 'legL', 'torso', 'skirt', 'legR', 'head', 'armB'] };
  S.skid = { label: 'Stopping', calm: 1, still: 2, loop: [['stop', 2, 30, 'out']] }; S.skidRight = { ...S.skid, loop: [['stopR', 2, 30, 'out']] };
  S.hello = { label: 'Saying hello', still: 10, loop: [['hiA', 4, 4, 'io'], ['hiB', 4, 4, 'io'], ['hiA', 4, 4, 'io'], ['hiB', 4, 4, 'io'], ['hiA', 4, 34, 'out', { act: (p, j) => { blink(14)(p, j); fang(p, j, 20); } }]] };
  S.showing = { label: 'Showing you something', still: 14, loop: [['showA', 6, 44, 'snap', { act: (p, j) => { blink(20)(p, j); if (j > 6 && j < 26) p.A[2] += Math.floor(j / 5) % 2 ? -14 : 0; if (j > 28) { p.h[4] += .6; p.l = [1, 0]; } } }], ['showB', 8, 48, 'io', { act: blink(10, 36) }]] };
  S.dancing = { label: 'Dancing', still: 6, loop: [...[0, 1, 2].flatMap(() => [['bopA', 4, 4, 'out'], ['bopB', 3, 3, 'in'], ['bopC', 4, 4, 'out'], ['bopB', 3, 3, 'in']]), ['bopD', 4, 24, 'cut', { via: MOVE.flick, act: (p, j) => { if (j > 12) p.e = ['happy', 'happy']; } }]] };
  S.sitting = { label: 'Sitting on a computer', still: 20, loop: [['sitA', 14, 26, 'io', { act: blink(12) }], ['sitB', 14, 22, 'io', { act: blink(8) }], ['sitA', 14, 14, 'io'], ['sitB', 14, 30, 'io', { act: (p, j) => { if (j > 6 && j < 24) { p.e = ['open', 'shut']; p.m = 'grin'; } } }]],
    fx(fx, f) { machine(fx, 240, f, true); } };

  const total = l => l.reduce((a, k) => a + k[1] + k[2], 0);
  for (const k in S) { const s = S[k]; s.intro = s.intro || []; for (const q of [...s.intro, ...s.loop]) if (q[4] && q[4].via) q[1] = q[4].via.length * 2; s.ticks = total(s.loop); s.introTicks = total(s.intro); s.len = s.ticks / FPS; }
  const STATES = { ...S, delegating: S.working, 'plugged-in': S.connected, computing: S.training, permission: S.asking };

  // ================================================================ in-betweens
  const nums = (a, b, k) => a.map((v, i) => lerp(v, b[i], k)), turnTo = (a, b, k) => a + ((((b - a) % 360) + 540) % 360 - 180) * k;
  function limbMix(s0, a, s1, b, s, k) { // arms swing on arcs: blend angle and length, never slide in a straight line
    const o = [], step = (x0, y0, x1, y1, X0, Y0, X1, Y1, px, py) => { const a0 = Math.atan2(y1 - y0, x1 - x0) / RAD, a1 = Math.atan2(Y1 - Y0, X1 - X0) / RAD, an = turnTo(a0, a1, k) * RAD, L = lerp(Math.hypot(x1 - x0, y1 - y0), Math.hypot(X1 - X0, Y1 - Y0), k); return [px + L * Math.cos(an), py + L * Math.sin(an)]; };
    const e = step(...s0, a[0], a[1], ...s1, b[0], b[1], ...s), w = step(a[0], a[1], a[2], a[3], b[0], b[1], b[2], b[3], ...e); return [...e, ...w, turnTo(a[4], b[4], k), lerp(a[5], b[5], k)]; }
  function between(a, b, k) { const q = k < .5 ? a : b, o = { ...q }; for (const c of ['h', 'n', 's', 'w', 'p', 'L', 'R', 'l', 'er', 'sq', 'wd']) o[c] = nums(a[c], b[c], k); o.h[2] = turnTo(a.h[2], b.h[2], k); for (const c of ['my', 'br', 'fl', 'air']) o[c] = lerp(a[c], b[c], k); o.lift = lerp(a.lift || 0, b.lift || 0, k);
    o.t = nums(a.t, b.t, k); o.fin = lerp(a.fin, b.fin, k); o.A = limbMix(a.s.slice(0, 2), a.A, b.s.slice(0, 2), b.A, o.s.slice(0, 2), k); o.B = limbMix(a.s.slice(2), a.B, b.s.slice(2), b.B, o.s.slice(2), k); return o; }
  const copy = d => ({ ...d, h: d.h.slice(), L: d.L.slice(), R: d.R.slice(), A: d.A.slice(), B: d.B.slice(), lift: d.lift || 0, warp: null, n: d.n.slice(), s: d.s.slice(), w: d.w.slice(), p: d.p.slice() });

  // ================================================================ renderer
  const NS = 'http://www.w3.org/2000/svg', fmt = v => Math.round(v * 10) / 10, HEAD = .9;
  const cw = p => { let a = 0; for (let i = 0, j = p.length - 1; i < p.length; j = i++) a += (p[j][0] - p[i][0]) * (p[j][1] + p[i][1]); return a < 0 ? p.slice().reverse() : p; };
  const path = (p, close) => { let s = 'M'; for (let i = 0; i < p.length; i++) s += (i ? 'L' : '') + fmt(p[i][0]) + ' ' + fmt(p[i][1]); return close ? s + 'Z' : s; };
  const paths = (l, close = true) => l.map(p => path(close ? cw(p) : p, close)).join('');
  const GROUPS = ['hair', 'fins', 'legR', 'legL', 'torso', 'skirt', 'head', 'armA', 'armB'];
  // a point t along a bone and u pixels to its side
  const along = (a, b) => { const dx = b[0] - a[0], dy = b[1] - a[1], L = Math.hypot(dx, dy) || 1, x = dx / L, y = dy / L; return (t, u) => [a[0] + dx * t - y * u, a[1] + dy * t + x * u]; };

  class CapriRig {
    constructor(svg) {
      this.svg = svg; svg.setAttribute('viewBox', VIEW.join(' ')); while (svg.firstChild) svg.removeChild(svg.firstChild);
      const el = (tag, at, par) => { const e = document.createElementNS(NS, tag); for (const k in at) e.setAttribute(k, at[k]); (par || svg).appendChild(e); return e; }; this.fx = {};
      const fxGroup = suf => { const g = el('g', {}); for (const k of FX_KEYS) { const at = k === 'cable' ? { fill: 'none', stroke: C.black, 'stroke-width': 6, 'stroke-linejoin': 'bevel' } : k === 'cableK' ? { fill: 'none', stroke: C.green, 'stroke-width': 6, 'stroke-linejoin': 'miter' } : k === 'bolt' ? { fill: 'none', stroke: C.green, 'stroke-width': 2.4 } : { fill: C[k] };
        if (k === 'cable') this.fx['cableRim' + suf] = el('path', { fill: 'none', stroke: C.rim, 'stroke-width': 9, 'stroke-linejoin': 'bevel' }, g); this.fx[k + suf] = el('path', at, g); } };
      fxGroup('B'); const fig = this.fig = el('g', {}); this.g = {}; const id = 'capri-' + (CapriRig.uid = (CapriRig.uid || 0) + 1);
      const pat = el('pattern', { id: id + 'p', patternUnits: 'userSpaceOnUse', width: 140, height: 140 }); el('rect', { width: 140, height: 140, fill: C.red }, pat); el('path', { d: GRAIN, fill: '#ffb3c4' }, pat); this.grain = `url(#${id}p)`;
      for (const n of GROUPS) { const g = this.g[n] = { el: el('g', {}, fig), slots: [] }; if (n === 'hair') { const h = this.hair = {}, rim = { fill: C.rim, transform: 'translate(3.4 2.6)' }; h.rimB = el('path', rim, g.el); h.back = el('path', { fill: C.black }, g.el); h.rim = el('path', rim, g.el); h.red = el('path', { fill: C.red }, g.el); h.clip = el('path', {}, el('clipPath', { id }, g.el));
          const s = el('g', { 'clip-path': `url(#${id})` }, g.el); h.field = el('g', {}, s); el('image', { x: FIELD[0], y: FIELD[1], width: FIELD[2], height: FIELD[3], href: grain(), preserveAspectRatio: 'none' }, h.field); h.cuts = el('path', { fill: C.black }, g.el); continue; }
        if (n === 'fins') { const h = this.fins = {}; h.rim = el('path', { fill: C.rim, transform: 'translate(3 2)' }, g.el); h.green = el('path', { fill: C.green }, g.el); h.red = el('path', { fill: C.red }, g.el); continue; }
        if (n === 'head') { const p = (f, par = g.el, at = {}) => el('path', { fill: f, ...at }, par), h = this.head = {}; h.rim = p(C.rim, g.el, { transform: 'translate(2 1.8)' }); h.skull = p(C.black); h.spikes = p(C.black); h.ridge = p(C.red); h.mask = p(C.green); h.clip = el('path', {}, el('clipPath', { id: id + 'm' }, g.el)); const m = el('g', { 'clip-path': `url(#${id}m)` }, g.el); h.eye = { black: p(C.black, m), ring: p(C.green, m), black2: p(C.black, m), blue: p(C.blue, m), white: p(C.white, m), lid: p(C.green, m), lash: p(C.black, m) }; h.teeth = p(C.white); h.line = el('path', { fill: 'none', stroke: C.white, 'stroke-width': 1.7, 'stroke-linejoin': 'miter' }, g.el); h.bang = p(C.red); continue; }
        g.rim = el('path', { fill: C.rim, stroke: C.rim, 'stroke-width': .8, 'stroke-linejoin': 'miter', transform: 'translate(3 1.4)' }, g.el); g.under = el('path', { fill: C.black, stroke: n === 'armA' ? '#6a1fb0' : n === 'armB' ? C.black : '#3a1160', 'stroke-width': n === 'armB' ? 1.8 : n === 'armA' ? 2 : 1.4, 'stroke-linejoin': 'round' }, g.el); for (let i = 0; i < 7; i++) g.slots.push(el('path', {}, g.el)); }
      this.rims = [...fig.querySelectorAll('path[transform^=translate]')].map(e => [e, ...e.getAttribute('transform').match(/[\d.]+/g).map(Number)]); this.flipped = 0;
      fxGroup(''); this.order = ''; this.last = null;
    }

    /** The drawing at tick f. Pure, so the mane can look back in time. from = pose being left, or null to loop forever. */
    pose(St, f, from) {
      const N = St.ticks; let seq = St.loop, prev, intro = false;
      if (from) { if (f < 0) return { p: copy(from), k: 0, j: 0 }; if (f < St.introTicks) { seq = St.intro; prev = from; intro = true; } else { f -= St.introTicks; if (f < N) prev = St.introTicks ? D[St.intro[St.intro.length - 1][0]] : from; } }
      if (!intro) f = ((f % N) + N) % N; let i = 0, t = f; while (i < seq.length - 1 && t >= seq[i][1] + seq[i][2]) { t -= seq[i][1] + seq[i][2]; i++; }
      const [name, move, , ease, o = {}] = seq[i], held = (key, j) => { const p = copy(D[key[0]]); if (key[4] && key[4].act) key[4].act(p, j); return p; };
      const before = i ? held(seq[i - 1], seq[i - 1][2] - 1) : prev || held(seq[seq.length - 1], seq[seq.length - 1][2] - 1), via = o.via || (prev && !i && !St.calm && (intro || !St.introTicks) ? MOVE.glitch : null);
      if (via && t < move) { const n = Math.floor(t * via.length / move), [side, kind, amt, face = {}] = via[n], a = before, b = held(seq[i], 0), p = side ? b : copy(a), dx = b.h[0] - a.h[0], dy = b.h[1] - a.h[1], L = Math.hypot(dx, dy); // no in-betweens: broken drawings instead
        p.warp = [kind, amt, L > 6 ? [dx / L, dy / L] : [1, 0], n]; if (face.e) p.e = [face.e, face.e]; if (face.size) p.h[3] *= face.size; return { p, k: i, j: t, intro, warp: p.warp, move: true }; }
      const p = t < move ? between(before, held(seq[i], 0), EASE[ease]((t + 1) / (move + 1))) : held(seq[i], t - move); return { p, k: i, j: t, tear: t < move + 5 ? o.tear : 0, intro, after: via === MOVE.glitch ? t - move : 99 }; }

    /** Draw `state` at time t (seconds). progress is 0..1 or null. from is rig.last of the state being left. */
    draw(state, t, progress = null, from = null) {
      const St = STATES[state] || S.idle, tick = Math.floor(t * FPS + 1e-6), f = tick - tick % 2, now = this.pose(St, f, from), p = now.p, N = this.N = St.ticks; this.last = p;
      const g = from ? Math.max(0, f - St.introTicks) : ((f % N) + N) % N, cyc = Math.max(1, Math.round(N / 52)), wave = (o, q = f) => Math.sin(TAU * (cyc * q / N + o));
      const lift = q => (St.float ? St.float * Math.sin(TAU * Math.max(1, Math.round(N / 80)) * q / N) : 0);
      const br = 1.5 * p.br * wave(0), dy = (p.lift || 0) + lift(f), Y = (pt, b = 1) => [pt[0], pt[1] + dy - br * b]; // breathing lifts the chest, then the head
      const pt = {}, [hx, hy, tilt, size, yaw] = p.h, s = p.s, w = p.w, h = p.p; pt.n = Y(p.n); pt.sa = Y([s[0], s[1]]); pt.sb = Y([s[2], s[3]]); pt.wa = Y([w[0], w[1]], .5); pt.wb = Y([w[2], w[3]], .5); pt.pa = Y([h[0], h[1]], .1); pt.pb = Y([h[2], h[3]], .1); { const fit = (a, b, w) => { const c = mixP(a, b, .5), L = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1; return [mixP(c, a, 2 * w / L), mixP(c, b, 2 * w / L)]; }; [pt.sa, pt.sb] = fit(pt.sa, pt.sb, 28.5 * p.wd[0]); [pt.wa, pt.wb] = fit(pt.wa, pt.wb, 15.5 * p.wd[1]); [pt.pa, pt.pb] = fit(pt.pa, pt.pb, 37.5 * p.wd[2]); } pt.h = [hx, hy + dy - 1.5 * p.br * wave(-.07) * 1.2];
      pt.ea = Y([p.A[0], p.A[1]], .8); pt.ha = Y([p.A[2], p.A[3]], .8); pt.eb = Y([p.B[0], p.B[1]], .8); pt.hb = Y([p.B[2], p.B[3]], .8); if (!St.floor) { const a = 1.6 * p.br, m = (q, x) => { q[0] += x; }, h1 = a * wave(.1), h2 = a * .5 * wave(.02), h3 = -a * .55 * wave(-.06), h4 = -a * .8 * wave(-.14); m(pt.pa, h1); m(pt.pb, h1); m(pt.wa, h2); m(pt.wb, h2); m(pt.sa, h3); m(pt.sb, h3); m(pt.n, h3); m(pt.h, h4); m(pt.ea, h3); m(pt.eb, h3); m(pt.ha, h3 * .4); m(pt.hb, h3 * .4); } // weight drifts through the hips, the chest counters, the head follows last
      for (const q of [pt.ha, pt.hb, pt.ea, pt.eb]) q[1] = Math.min(q[1], GROUND - 6); // nothing goes through the floor
      const feet = St.float ? 1 : p.lift ? 1 : 0; pt.kl = [p.L[0], p.L[1] + dy * (feet ? 1 : .5)]; pt.al = [p.L[2], p.L[3] + dy * feet]; pt.kr = [p.R[0], p.R[1] + dy * (feet ? 1 : .5)]; pt.ar = [p.R[2], p.R[3] + dy * feet];
      const lines = [[pt.sa, pt.sb], [pt.wa, pt.wb], [pt.pa, pt.pb]]; pt.rib = (i, u, v) => { const A = lines[i], B = lines[i + 1]; return mixP(mixP(A[0], A[1], (u + 1) / 2), mixP(B[0], B[1], (u + 1) / 2), v); };
      pt.jl = pt.rib(1, -.4, 1.12); pt.jr = pt.rib(1, .52, 1.2);
      // two fixed bones between two points, bending to the side the drawing bends. A drawing may foreshorten a limb (its own bones shorter), never stretch it
      const reach = (a, mid, b, l1, l2) => { const own = (Math.hypot(mid[0] - a[0], mid[1] - a[1]) + Math.hypot(b[0] - mid[0], b[1] - mid[1])) / (l1 + l2), f = clamp(own, .8, 1); l1 *= f; l2 *= f; let dx = b[0] - a[0], dy = b[1] - a[1], D = Math.hypot(dx, dy) || 1; const most = (l1 + l2) * .995 / f * 1; if (D > (l1 + l2) * .995) { const g = Math.min(D, most) / (l1 + l2) / .995; l1 *= g; l2 *= g; if (D > most) { b[0] = a[0] + dx * most / D; b[1] = a[1] + dy * most / D; dx = b[0] - a[0]; dy = b[1] - a[1]; D = most; } } D = Math.max(D, Math.abs(l1 - l2) + 1);
        const x = (D * D + l1 * l1 - l2 * l2) / (2 * D), h = Math.sqrt(Math.max(0, l1 * l1 - x * x)), sd = dx * (mid[1] - a[1]) - dy * (mid[0] - a[0]) > 0 ? 1 : -1; mid[0] = a[0] + dx / D * x - dy / D * h * sd; mid[1] = a[1] + dy / D * x + dx / D * h * sd; };
      reach(pt.jl, pt.kl, pt.al, LEN.thigh, LEN.shin); reach(pt.jr, pt.kr, pt.ar, LEN.thigh, LEN.shin); reach(pt.sa, pt.ea, pt.ha, LEN.upper, LEN.fore); reach(pt.sb, pt.eb, pt.hb, LEN.upper, LEN.fore);
      // tearing for the glitch frames
      const warp = now.warp, sd = Math.floor(f / 2), cx = pt.h[0], cy = pt.h[1] + 40, bend = !warp ? null : { // the silhouette itself is bent, point by point
        slice: a => ({ h: 10 + 14 * hash(sd * 3.1), o: 900 + sd * 7 % 20, shift: n => { const low = n * (10 + 14 * hash(sd * 3.1)) - 900 - sd * 7 % 20 > pt.wa[1] ? .22 : 1; return hash(n * 3.3 + sd) > .42 ? rnd(n * 5 + sd * 11, 84 * a * low) : 0; } }), // tears the hair and head, barely touches the legs
        gone: () => () => [-9999, -9999],
        streak: a => ([x, y]) => [cx + (x - cx) * a + (a < .15 ? rnd(Math.floor(y / 90) + sd, 2) : rnd(Math.floor(y / 60) + sd, 6)), 270 + (y - 270) * (1 + .1 * (1 - a))],
        twist: a => ([x, y]) => { const X = x - cx, Z = y - cy, th = a * Math.hypot(X, Z) / 215, k = 1 - .1 * Math.min(1.5, Math.abs(a)), c = Math.cos(th), n = Math.sin(th); return [cx + (X * c - Z * n) * k, cy + (X * n + Z * c) * k]; },
        comet: a => { const [vx, vy] = warp[2]; return ([x, y]) => { const X = x - cx, Z = y - cy, back = -(X * vx + Z * vy), across = Z * vx - X * vy, n = .15 + .85 * hash(Math.floor(across / 46) + 3 + sd); return [x - vx * 280 * a * n * clamp(.2 + back / 230), y - vy * 280 * a * n * clamp(.2 + back / 230)]; }; },
      }[warp[0]](warp[1]);
      const tear = now.tear, W = bend || (tear ? { h: 17, o: 900, shift: n => hash(n * 3.3 + sd) > .5 ? rnd(n + sd * 7, 80 * tear) : 0 } : null), cutAt = (l, h, o, closed) => { const out = []; for (let i = 0; i < l.length; i++) { const a = l[i], b = l[(i + 1) % l.length], put = (x, y, n) => out.push([x + W.shift(n), y]), n0 = Math.floor((a[1] + o) / h), n1 = Math.floor((b[1] + o) / h); put(a[0], a[1], n0); if (n0 === n1 || (!closed && i === l.length - 1)) continue; const s = Math.sign(n1 - n0); for (let n = n0; n !== n1; n += s) { const y = (s > 0 ? n + 1 : n) * h - o, x = lerp(a[0], b[0], (y - a[1]) / (b[1] - a[1])); put(x, y, n); put(x, y, n + s); } } return out; };
      const bendAll = (l, closed) => !W ? l : W.shift ? l.map(q => cutAt(q, W.h, W.o, closed)) : l.map(q => (closed ? dense(q) : q).map(W)), d = l => paths(bendAll(l, true)); d.open = l => paths(bendAll(l, false), false);
      const put2 = (n, under, list) => { const G = this.g[n], u = d(under); G.under.setAttribute('d', u); G.rim.setAttribute('d', u); G.slots.forEach((e, i) => { const it = list[i]; e.setAttribute('d', it ? d(it[1]) : ''); if (it) e.setAttribute('fill', it[0] === 'red' ? this.grain : C[it[0]] || it[0]); }); };
      const old = f % 2 >= 0 ? [1, 2].map(b => this.pose(St, f - b, from).p) : []; this.limbs(p, pt, put2, old); this.torso(p, pt, put2); this.face(p, pt, d); this.locks(p, pt, St, f, from, cyc, d, lift); this.floaters(p, pt, St, f, cyc, d);
      const order = ['hair', 'fins', ...p.z], key = order.join(); if (key !== this.order) { this.order = key; for (const n of order) this.fig.appendChild(this.g[n].el); }
      const flip = p.flip ? 1 : 0; if (flip !== this.flipped) { this.flipped = flip; this.fig.setAttribute('transform', flip ? 'rotate(180 320 284)' : ''); for (const [e, x, y] of this.rims) e.setAttribute('transform', `translate(${flip ? -x : x} ${flip ? -y : y})`); }
      const fx = {}; for (const b of ['', 'B']) for (const k of FX_KEYS) fx[k + b] = []; const chest = mixP(mixP(pt.sa, pt.sb, .5), mixP(pt.wa, pt.wb, .5), .42);
      if (St.fx) St.fx(fx, Math.floor((now.intro ? f : g) / 2) * 2, progress, { head: pt.h, A: pt.ha, B: pt.hb, chest, eye: [pt.h[0] + 15 * size * Math.cos(tilt * RAD) + 22 * yaw, pt.h[1] + 15 * size * Math.sin(tilt * RAD)], gripA: grip(pt.ha, p.A[4]), gripB: grip(pt.hb, p.B[4]), warp }, this, now.k, now.j, now.intro);
      if (warp && warp[0] === 'slice') strips(fx, p.flip ? [640 - pt.h[0], 568 - pt.h[1]] : pt.h, Math.round(4 + 9 * warp[1]), sd, 1.1); // colour bars torn out of the hair
      if (now.after < 12 && now.after % 4 < 3) strips(fx, p.flip ? [640 - pt.h[0], 568 - pt.h[1]] : pt.h, now.after < 5 ? 4 : 2, sd, .7); // the last bars die away
      for (const b of ['', 'B']) for (const k of FX_KEYS) { const q = paths(fx[k + b], !/cable|bolt/.test(k)); this.fx[k + b].setAttribute('d', q); if (k === 'cable') this.fx['cableRim' + b].setAttribute('d', q); }
    }

    limbs(p, pt, put2, old) {
      const rib = pt.rib, W = (F, l, m) => l.map(([t, u]) => F(t, u * m)), knot = ([x, y], r) => disc(x, y, r, 6);
      const leg = (n, a, k, b, foot) => { const S = SHEET[n], home = n === 'legL' ? -1 : 1, m = (foot[4] || home) * home < -.3 ? -1 : 1, T = along(a, k), Q = along(k, b), an = (90 - foot[4] * 12 - foot[5]) * RAD, F = along(b, [b[0] + 84 * Math.cos(an), b[1] + 84 * Math.sin(an)]);
        const thigh = S.thigh.map(l => W(T, l, m)), shin = W(Q, S.shin[0], m), ft = W(F, S.foot[0], m), all = [thigh[0], knot(k, 7.6), shin, knot(b, 5), ft];
        put2(n, all, n === 'legL' ? [['black', all], ['green', [thigh[1]]]] : [['red', all], ['black', thigh.slice(1)]]); if (n === 'legR') { pt.thigh = (l) => W(T, l, m); pt.seat = T; } };
      leg('legL', pt.jl, pt.kl, pt.al, p.L); leg('legR', pt.jr, pt.kr, pt.ar, p.R);
      const arm = (n, a, e, w, v, type, m) => { const S = SHEET[n], side = (e[0] - a[0]) * (w[1] - a[1]) - (e[1] - a[1]) * (w[0] - a[0]) > 0 ? 1 : -1, U = along(a, e), F = along(e, w), k = v[5] * HAND, c = Math.cos(v[4] * RAD), q = Math.sin(v[4] * RAD), up = S.upper.map(l => W(U, l, n === 'armA' ? 1 : 1)), fore = W(F, S.fore[0], 1);
        const hand = HANDS[type].map(([x, y]) => { x *= m * k; y *= k; return [w[0] + x * c - y * q, w[1] + x * q + y * c]; }), all = [up[0], knot(e, 7), fore, hand];
        put2(n, all, n === 'armA' ? [['black', all], ['green', [up[1]]]] : [['red', all], ['black', [up[1]]]]); };
      arm('armA', pt.sa, pt.ea, pt.ha, p.A, p.gA, 1); arm('armB', pt.sb, pt.eb, pt.hb, p.B, p.gB, -1);
    }

    torso(p, pt, put2) {
      const G = l => l.map(([i, u, v]) => pt.rib(i, u, v)), T = TORSO, black = [G(T.black), G(T.neck)], th = pt.thigh;
      const N = along(pt.n, pt.h), L = Math.hypot(pt.h[0] - pt.n[0], pt.h[1] - pt.n[1]), k = Math.min(1, 34 / L); black.push([N(-.12, 9), N(k * .5, 6.5), N(k, 7), N(k, -7), N(k * .5, -6), N(-.12, -9)]);
      put2('torso', black, [['black', black], ['red', T.red.map(G)], ['green', T.green.map(G)], ['black', T.straps.map(G)]]);
      const Z = pt.seat, wrap = p.seat ? [pt.rib(1, -1, .62), pt.rib(1, -.4, .82), pt.rib(1, .5, .8), pt.rib(1, 1.02, .6), pt.rib(1, 1.12, 1.1), Z(-.2, -14), Z(-.04, -21), Z(.36, -17.5), Z(.5, -13), Z(.34, 4), Z(.3, 17), Z(.1, 19)] : [...G(WRAP.top), ...th(WRAP.hem), ...G(WRAP.left)], vein = q => { const a = q[0], b = q[q.length - 1], c = [b[0] - a[0], b[1] - a[1]], M = Math.hypot(...c) || 1, x = -c[1] / M * .5, y = c[0] / M * .5; return [[a[0] + x, a[1] + y], [b[0] + x, b[1] + y], [b[0] - x, b[1] - y], [a[0] - x, a[1] - y]]; };
      put2('skirt', [wrap], [['black', [wrap]], ['#96323c', p.seat ? [vein([pt.rib(1, .1, .92), Z(.4, -12)]), vein([pt.rib(1, .45, .92), Z(.24, -15)]), vein([pt.rib(1, .8, .86), Z(.08, -17)]), vein([Z(.24, 12), Z(.42, -6)])] : [[1.1, 4.9], [1.4, 3.9], [1.62, 3.75], [1.95, 2.9], [2.1, 2.2], [3.4, 2.5]].map(([a, b]) => { const at = (l, t) => mixP(l[Math.floor(t)], l[Math.min(l.length - 1, Math.floor(t) + 1)], t % 1), tp = at(G(WRAP.top), a), hm = at(th(WRAP.hem), b); return vein([mixP(tp, hm, .06), mixP(tp, hm, .86)]); }) ]]);
    }

    // the loose green and red shards that hang by her feet in the model sheet
    floaters(p, pt, St, f, cyc, d) {
      const h = this.fins, k = p.fin; if (k < .05) { for (const n in h) h[n].setAttribute('d', ''); return; }
      const N = St.ticks, q = f - f % 2, put = (l, a, [ox, oy], ph) => l.map((s, i) => { const t = TAU * (cyc * q / N + ph + i * .23), r = .05 * Math.sin(t), c = Math.cos(r), n = Math.sin(r); return s.map(([x, y]) => [a[0] + ox + (x * c - y * n) * k, a[1] + oy + 4 * Math.sin(t + 1) + (x * n + y * c) * k]); });
      const l = pt.al, r = pt.ar, g = put(FINS.green, l, [0, 0], 0), e = put(FINS.red, r, [4, 0], .4); h.green.setAttribute('d', d(g)); h.red.setAttribute('d', d(e)); h.rim.setAttribute('d', d([...g, ...e])); }

    face(p, pt, d) {
      const [, , tilt, size, yaw] = p.h, k = HEAD * size, c = Math.cos(tilt * RAD) * k, s = Math.sin(tilt * RAD) * k, F = (x, y) => [pt.h[0] + x * c - y * s, pt.h[1] + x * s + y * c];
      const R = 58, ya = clamp(yaw, -1.2, 1.2) * 48 * RAD, sy = Math.sin(ya), turn = (x, m = 1) => R * (Math.sin(clamp(Math.asin(clamp(x / R, -1, 1)) + ya * m, -1.5, 1.5)) - .55 * sy * m), on = (l, m = 1) => l.map(q => q.map(([x, y]) => F(turn(x, m), y * p.my + Math.abs(sy) * x * .05 * Math.sign(sy)))), h = this.head;
      const [kind, mp, jaw, low] = MOUTHS[p.m] || MOUTHS.smile, skull = d(on([SKULL.map(([x, y]) => [x, y === 1000 ? jaw : y])], .55)); h.rim.setAttribute('d', skull); h.skull.setAttribute('d', skull); const wide = (x, m) => Math.abs(x) > 40 ? turn(Math.sign(x) * 40, m) + (x - Math.sign(x) * 40) : turn(x, m); // blades run past the edge of the head
      h.spikes.setAttribute('d', d(SPIKES.map((q, i) => q.map(([x, y]) => F(wide(x, .55) * (i ? 1 : 1 + .25 * clamp(-yaw, -.6, .6)), y))))); h.ridge.setAttribute('d', yaw < .5 ? d(on([RIDGE], .55)) : ''); const mask = d(on([MASK])); h.mask.setAttribute('d', mask); h.clip.setAttribute('d', mask);
      const o = { black: [], ring: [], black2: [], blue: [], white: [], lid: [], lash: [] }, inv = 1 / p.my; EYES[p.e[0]](o, -EYE_X, -1, p.l, p.er[0]); EYES[p.e[1]](o, EYE_X, 1, p.l, p.er[1]);
      for (const n in o) h.eye[n].setAttribute('d', d(on(p.my === 1 ? o[n] : o[n].map(q => { let cy = 0; q.forEach(v => cy += v[1]); const b = cy < 0 ? -6.6 : 6; return q.map(([x, y]) => [x, b + (y - b) * inv]); }))));
      h.teeth.setAttribute('d', kind === 'white' ? d(on(low ? [mp, P(low)] : [mp], .9)) : ''); h.line.setAttribute('d', kind === 'line' ? d.open(on([mp], .9)) : '');
      h.bang.setAttribute('d', d(on([[[-44, -20], [-19, -32], [-37, -6]], ...(p.e[0] === 'four' ? [] : [[[-10, -33], [10, -33], [0, -3]]]), [[8, -32], [46, -30], [24, -8]]])));
    }

    /** Hair. The core barely moves. Each slab is rigid: it swings and stretches from its root, late, and is redrawn on threes. */
    locks(p, pt, St, f, from, cyc, d, lift) {
      const N = St.ticks, q = f - f % 3, fl = p.fl, past = [0, 1, 2, 3, 4, 5, 6].map(b => b ? this.pose(St, f - b, from).p : p), H = past.map((o, i) => [o.h[0], o.h[1] + (o.lift || 0) + lift(f - i), o.h[2]]);
      const place = (s, i, red) => {
        const now = H[s.lag], T = past[Math.min(s.lag, 3)].t, [trail, up, droop, wild, bed] = T, side = s.root[0] + 60 * Math.cos(s.dir) < 0 ? -1 : 1, hang = clamp(Math.sin(s.dir) * 1.4 + .35), loose = s.lag / 4;
        let a = fl * loose * 3.2 * RAD * Math.sin(TAU * (cyc * q / N - i * .17)); // slow swing, one slab after another
        a += clamp(now[0] - H[0][0], -60, 60) * -.0075 * Math.sin(s.dir) * loose; a += clamp(now[1] - H[0][1], -60, 60) * (St.floor ? .002 : .0075) * Math.cos(s.dir) * loose; // thrown by the head
        a -= trail * .3 * Math.sin(s.dir) * loose; a -= up * hang * side * .75 * loose; a += droop * (1 - hang) * side * .5 * loose; // drawing's own shape
        let len = 1 + fl * .02 * Math.sin(TAU * (cyc * q / N + i * .31)) + wild * .16 * loose; if (wild > .05) { const b = p.boil == null ? Math.floor(f / 3) : p.boil; a += rnd(b * 13 + i, .16) * wild * loose; len += rnd(b * 17 + i, .16) * wild * loose; } // charged hair is redrawn every pose
        const c = Math.cos(a), n = Math.sin(a), kick = St.floor ? .45 : 1.15, lx = clamp((now[0] - H[0][0]) * kick, -70, 70), ly = clamp((now[1] - H[0][1]) * kick, -70, 70), tl = clamp((p.h[2] * .4 + now[2] * .6) * .45, -22, 22) * RAD, tc = Math.cos(tl), ts = Math.sin(tl);
        return s.pts.map(([x, y]) => { let X = (x - s.root[0]) * len, Y = (y - s.root[1]) * len; const far = Math.min(1, Math.hypot(X, Y) / 130); [X, Y] = [X * c - Y * n + s.root[0], X * n + Y * c + s.root[1]];
          const high = clamp(-Y / 230); X += trail * 78 * high * high + trail * 26 * clamp(Y / 90); if (Y < 0) { Y *= 1 - .34 * droop; X *= 1 + .16 * droop; } else Y *= 1 + .22 * droop; // the top leans, the ends drag
          if (bed > .01) { const g = bed * (1.38 - .2 * clamp(-X / 160)), co = Math.cos(g), si = Math.sin(g); [X, Y] = [(X * co - Y * si) * (1 - .08 * bed) + 6 * bed, X * si + Y * co]; if (Y > 60) X = Math.max(X, lerp(-200, 104 + .12 * (Y - 60), bed)); } // asleep: it slides off her head and down her back
          X += lx * far; Y += ly * far; [X, Y] = [X * tc - Y * ts, X * ts + Y * tc]; X += pt.h[0]; Y += pt.h[1]; if (St.floor && Y > GROUND - 4) Y = GROUND - 4 + (Y - GROUND + 4) * .05; return [X, Y]; }); };
      const h = this.hair, red = d(SLABS.map((s, i) => place(s, i))), back = d(BLACKS.map((s, i) => place(s, i + 3))); h.rimB.setAttribute('d', back); h.back.setAttribute('d', back); h.rim.setAttribute('d', red); h.red.setAttribute('d', red); h.clip.setAttribute('d', red); h.cuts.setAttribute('d', d(CUTS.map((s, i) => place(s, i + 1))));
      h.field.setAttribute('transform', `translate(${fmt(H[1][0])} ${fmt(H[1][1])})`);
    }
  }
  Object.assign(CapriRig, { STATES, FPS, COLORS: C, VIEW, DRAWINGS: D });
  /** One connected computer as SVG markup, the same drawing she plugs into and sits on. Draw it on a CapriRig.VIEW canvas; it stands at x 0 to 160. */
  CapriRig.machine = (tick, live) => { const fx = {}; for (const k of FX_KEYS) fx[k + 'B'] = []; machine(fx, 0, tick, live); return ['rim', 'black', 'dark', 'green', 'red'].map(k => `<path fill="${C[k]}" d="${paths(fx[k + 'B'])}"/>`).join(''); };
  CapriRig.moves = ['walk', 'walkRight', 'run', 'runRight', 'hello', 'showing', 'dancing', 'sitting'];
  CapriRig.stateNames = ['idle', 'connected', 'listening', 'thinking', 'asking', 'working', 'training', 'success', 'error', 'sleeping'];
  root.CapriRig = CapriRig;

  // ================================================================ <capri-character>
  if (root.customElements && !root.customElements.get('capri-character')) {
    root.customElements.define('capri-character', class extends HTMLElement {
      static get observedAttributes() { return ['state', 'progress', 'motion']; }
      connectedCallback() {
        if (!this.rig) { const sh = this.attachShadow({ mode: 'open' }), st = document.createElement('style');
          st.textContent = ':host{display:inline-block;pointer-events:none}svg{display:block;width:100%;height:100%;overflow:visible}';
          const svg = document.createElementNS(NS, 'svg'); svg.setAttribute('role', 'img'); sh.append(st, svg); this.rig = new CapriRig(svg); }
        this.mq = matchMedia('(prefers-reduced-motion: reduce)'); this.onmq = () => this.restart(); this.mq.addEventListener('change', this.onmq);
        this.onvis = () => this.restart(); document.addEventListener('visibilitychange', this.onvis); this.sync(); this.restart();
      }
      disconnectedCallback() { clearInterval(this.timer); this.mq.removeEventListener('change', this.onmq); document.removeEventListener('visibilitychange', this.onvis); }
      attributeChangedCallback(n, o, v) { if (o !== v && this.rig && this.mq) { this.sync(); if (n !== 'progress' || this.still) this.restart(); } }
      get still() { return this.getAttribute('motion') === 'off' || this.mq.matches; }
      sync() { const s = STATES[this.getAttribute('state')] ? this.getAttribute('state') : 'idle'; const p = this.getAttribute('progress'); this.p = p == null || p === '' || isNaN(+p) ? null : clamp(+p);
        if (s !== this.cur) { this.from = this.rig.last; this.cur = s; this.t0 = performance.now(); }
        this.rig.svg.setAttribute('aria-label', 'Capri: ' + STATES[s].label + (STATES[s].progress && this.p != null ? ' ' + Math.round(this.p * 100) + '%' : '')); }
      restart() { clearInterval(this.timer); const St = STATES[this.cur]; if (this.still) { this.rig.draw(this.cur, St.still / FPS, this.p); return; } if (document.hidden) return;
        const step = () => this.rig.draw(this.cur, (performance.now() - this.t0) / 1000, this.p, this.from); step(); this.timer = setInterval(step, 1000 / FPS); }
    });
  }

})(typeof window !== 'undefined' ? window : globalThis);
