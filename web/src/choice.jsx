import { Icon } from './icons.jsx';

// Choice is a list to pick one from.
export function Choice({ label, options, value, onPick }) {
  return (
    <div class="choice" role="radiogroup" aria-label={label}>
      {options.map(([v, text, hint]) => (
        <button key={v} type="button" role="radio" aria-checked={v === value} onClick={() => onPick(v)}>
          <Icon name={v === value ? 'check' : 'blank'} /><span class="grow">{text}{hint && <small>{hint}</small>}</span>
        </button>
      ))}
    </div>
  );
}
