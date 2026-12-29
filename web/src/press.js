// What opens the menu of something in a list: a right click, the menu key, or
// on a touch screen a long press.
const HOLD = 500;
let hold = null; // {timer, x, y} while a finger is down
let held = false; // the long press did something, so letting go is no tap
let touched = 0;

const letGo = () => { clearTimeout(hold?.timer); hold = null; };

// pressable gives the handlers of an element; onPress gets where it was.
// onHold is for a long press, when that does something else.
export const pressable = (onPress, onHold = onPress) => ({
  onContextMenu: (e) => {
    e.preventDefault();
    // A long press: the timer below does it, as not every browser tells.
    if (Date.now() - touched < 1500) return;
    const box = e.currentTarget.getBoundingClientRect();
    onPress(e.clientX || e.clientY ? { x: e.clientX, y: e.clientY } : { x: box.left + 24, y: box.top + 24 });
  },
  onPointerDown: (e) => {
    held = false;
    if (e.pointerType !== 'touch') return;
    touched = Date.now();
    letGo();
    const at = { x: e.clientX, y: e.clientY };
    hold = { ...at, timer: setTimeout(() => { hold = null; held = true; touched = Date.now(); navigator.vibrate?.(20); onHold(at); }, HOLD) };
  },
  onPointerMove: (e) => { if (hold && Math.hypot(e.clientX - hold.x, e.clientY - hold.y) > 10) letGo(); },
  onPointerUp: letGo,
  onPointerCancel: letGo,
  // Without this the finger that lets go taps on the menu that just opened.
  onTouchEnd: (e) => { if (held) { held = false; e.preventDefault(); } },
});
