// What subtitles can look like, for the web player and seer's own player on the
// TV. The Android app has the same in core/model: SubtitleLook.kt, and the
// server knows the names (Look in internal/play).
import { strings } from './strings.js';

const words = strings.play;

// Some fonts are small or wide for their size, which scale makes up for.
export const fonts = {
  standard: { label: words.fontStandard, family: "Inter, system-ui, sans-serif", scale: 1 },
  narrow: { label: words.fontNarrow, family: "'Barlow Condensed', 'Arial Narrow', sans-serif", scale: 1.15 },
  rounded: { label: words.fontRounded, family: "Nunito, system-ui, sans-serif", scale: 1.05 },
  serif: { label: words.fontSerif, family: "'Source Serif 4', Georgia, serif", scale: 1.05 },
  typewriter: { label: words.fontTypewriter, family: "'JetBrains Mono', monospace", scale: 0.9 },
};
export const inks = {
  white: { label: words.white, colour: '#ffffff' },
  grey: { label: words.grey, colour: '#bfbfbf' },
  yellow: { label: words.yellow, colour: '#ffe24a' },
  green: { label: words.green, colour: '#7df08a' },
  cyan: { label: words.cyan, colour: '#6fe8ff' },
};
// How far the black edge comes out of the letters, in parts of their size.
export const outlines = {
  none: { label: words.none, width: 0 },
  thin: { label: words.thin, width: 0.035 },
  normal: { label: words.normal, width: 0.07 },
  thick: { label: words.thick, width: 0.11 },
};
// How far it falls to the right and down, how much it fades and how dark it is.
export const shadows = {
  none: { label: words.none, x: 0, y: 0, blur: 0, dark: 0 },
  soft: { label: words.soft, x: 0, y: 0.05, blur: 0.2, dark: 0.8 },
  strong: { label: words.strong, x: 0.12, y: 0.12, blur: 0.08, dark: 0.9 },
};
export const backgrounds = {
  none: { label: words.none, dark: 0 },
  half: { label: words.half, dark: 0.6 },
  black: { label: words.black, dark: 1 },
};

// What can be chosen, in the order both apps list it.
export const lookOptions = [
  ['font', words.font, fonts], ['colour', words.colour, inks], ['outline', words.outline, outlines],
  ['shadow', words.shadow, shadows], ['background', words.background, backgrounds],
];

export const usualLook = { font: 'standard', colour: 'white', outline: 'normal', shadow: 'soft', background: 'none' };

// chosen is what a style has of an option. A server or TV that was not updated
// yet doesn't send all of them.
export const chosen = (style, key, all) => (all[style[key]] ? style[key] : usualLook[key]);

// other is the next or the previous choice, and starts again after the last.
export function other(style, key, all, step) {
  const names = Object.keys(all);
  return names[(names.indexOf(chosen(style, key, all)) + step + names.length) % names.length];
}

const em = (n) => `${Number(n.toFixed(4))}em`;

// lookOf is the CSS for text of this size in pixels. The edge is made of shadows
// all around the letters: the browser of a TV draws a real outline over them.
export function lookOf(style, size) {
  const [font, ink, outline, shadow, background] = lookOptions.map(([key, , all]) => all[chosen(style, key, all)]);
  const around = [];
  for (let i = 0; outline.width && i < 16; i++) around.push(`${em(Math.cos((i * Math.PI) / 8) * outline.width)} ${em(Math.sin((i * Math.PI) / 8) * outline.width)} 0 #000`);
  // The shadow is that of the letters with their edge.
  const by = shadow.x ? outline.width * 0.7 : 0;
  if (shadow.dark) around.push(`${em(shadow.x + by)} ${em(shadow.y + by)} ${em(shadow.blur + outline.width * (shadow.x ? 0 : 1))} rgba(0, 0, 0, ${shadow.dark})`);
  return {
    text: { fontSize: `${size * font.scale}px`, fontFamily: font.family, color: ink.colour, textShadow: around.join(', ') || 'none' },
    box: background.dark ? { background: `rgba(0, 0, 0, ${background.dark})`, padding: '.12em .45em .16em', borderRadius: '.12em' } : {},
  };
}
