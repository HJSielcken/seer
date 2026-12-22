const paths = {
  week: <path d="M4 6h16v14H4zM4 10h16M8 3v4M16 3v4" />,
  search: <><circle cx="11" cy="11" r="7" /><path d="m20 20-4-4" /></>,
  library: <path d="M5 4v16M10 4v16M15 5l4 15" />,
  activity: <path d="M12 4v12M6 11l6 6 6-6M5 21h14" />,
  requests: <path d="M4 5h16v11H9l-5 4zM12 8v5M9.5 10.5h5" />,
  calendar: <path d="M4 6h16v14H4zM4 10h16M8 3v4M16 3v4M8 14h.01M12 14h.01M16 14h.01M8 17h.01M12 17h.01" />,
  users: <><circle cx="9" cy="8" r="3.5" /><path d="M3 20c0-4 2.5-6 6-6s6 2 6 6M16 5a3.5 3.5 0 0 1 0 6.5M17.5 14.5c2.2.7 3.5 2.5 3.5 5.5" /></>,
  user: <><circle cx="12" cy="8" r="4" /><path d="M4 21c0-4.5 3-7 8-7s8 2.5 8 7" /></>,
  system: <path d="M3 12h4l3-7 4 14 3-7h4" />,
  settings: <><path d="M4 7h10M18 7h2M4 17h2M10 17h10" /><circle cx="16" cy="7" r="2" /><circle cx="8" cy="17" r="2" /></>,
  play: <path d="M7 4l13 8-13 8z" fill="currentColor" />,
  pause: <path d="M8 5v14M16 5v14" />,
  plus: <path d="M12 5v14M5 12h14" />,
  minus: <path d="M6 12h12" />,
  check: <path d="M5 13l5 5L20 7" />,
  more: <path d="M5 12h.01M12 12h.01M19 12h.01" stroke-width="3.5" />,
  warn: <path d="M12 4 2.5 20h19zM12 10v5M12 17.5v.01" />,
  x: <path d="M6 6l12 12M18 6 6 18" />,
  right: <path d="m9 5 7 7-7 7" />,
  open: <path d="m5 9 7 7 7-7" />,
  left: <path d="m15 5-7 7 7 7" />,
  up: <path d="M12 20V5M6 11l6-6 6 6" />,
  down: <path d="M12 4v15M6 13l6 6 6-6" />,
  top: <path d="M5 4h14M12 21V9M6 14l6-6 6 6" />,
  fast: <path d="M4 5l8 7-8 7zM12 5l8 7-8 7z" />,
  refresh: <path d="M20 11a8 8 0 0 0-14.5-4L3 9.5M3 4v5.5h5.5M4 13a8 8 0 0 0 14.5 4l2.5-2.5M21 20v-5.5h-5.5" />,
  trash: <path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13" />,
  sun: <><circle cx="12" cy="12" r="4" /><path d="M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M19 5l-2 2M7 17l-2 2" /></>,
  moon: <path d="M20 14A8.5 8.5 0 0 1 10 4a8.5 8.5 0 1 0 10 10z" />,
  screen: <path d="M3 5h18v12H3zM8 21h8M12 17v4" />,
  out: <path d="M10 4H4v16h6M15 8l4 4-4 4M19 12H9" />,
  terminal: <path d="M5 7l5 5-5 5M12 18h7" />,
  grid: <path d="M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z" />,
  list: <path d="M4 6h16M4 12h16M4 18h16" />,
  eye: <><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></>,
  info: <><circle cx="12" cy="12" r="9" /><path d="M12 11v6M12 7.5v.01" /></>,
  link: <path d="M14 4h6v6M20 4l-9 9M18 14v6H4V6h6" />,
  subtitle: <path d="M3 5h18v14H3zM7 15h4M14 15h3" />,
};

export function Icon({ name, size = 18, width = 2 }) {
  return (
    <svg class="ic" aria-hidden="true" width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor"
      stroke-width={width} stroke-linecap="round" stroke-linejoin="round">{paths[name]}</svg>
  );
}
