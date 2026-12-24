// The texts seer shares with its Android app, from core/strings/en.json.
import strings from '../../core/strings/en.json';

export { strings };

// fill puts values in the {places} of a text.
export const fill = (text, values) => text.replace(/\{(\w+)\}/g, (_, name) => values[name]);
