import { AlarmClock, Bookmark, CalendarDays, Dice5, ListChecks, Signpost, History, ArrowUpRight, Search } from 'lucide-react';

const ideas = [
  'Teach me one surprising thing about the place I live. Ask me where to start.',
  'Turn three ingredients I have at home into a dinner I’ve never made. Ask what’s in my kitchen.',
  'Give me a five-minute creative challenge using just a pen and a scrap of paper.',
  'Plan a small adventure I can have this afternoon without spending money. Ask me one question first.',
  'Teach me something fascinating through a guessing game. Give me just the first clue.',
];

// The illustration stays local, scales with the viewport and needs no web font.
export function PaperPlane() {
  return (
    <svg aria-hidden="true" className="paper-plane" viewBox="0 0 228 92" fill="none" strokeLinecap="round" strokeLinejoin="round">
      <path
        className="trail"
        d="M5 60C32 80 83 84 89 51C93 25 57 33 65 55C76 83 119 62 133 45"
        stroke="currentColor"
        strokeDasharray="3 5"
        strokeWidth="1.6"
      />
      <g className="glider">
        <path d="M108 32L176 10L142 64L133 43Z" fill="#ffca55" stroke="#cf7715" strokeWidth="1.4" />
        <path d="M133 43L176 10L142 64Z" fill="#ffae25" stroke="#cf7715" strokeWidth="1.4" />
        <path d="M128 55L128 41L176 10L134 44Z" fill="#fff0b3" stroke="#cf7715" strokeWidth="1.4" />
        <path d="M128 55L134 44L137 51Z" fill="#b8630a" />
      </g>
      <path d="M41 15Q42 24 50 24Q42 25 41 33Q40 25 32 24Q40 23 41 15" fill="#f5a719" />
      <path d="M192 45Q194 57 204 57Q194 58 192 69Q191 58 181 57Q191 56 192 45" fill="#60b9ab" />
      <circle cx="209" cy="28" r="2.7" fill="#f49a76" />
      <circle cx="110" cy="81" r="2.5" fill="#f7ae2c" />
      <path d="M84 15l5 6m4-11l1 6m68 58l6 5" stroke="currentColor" strokeWidth="1.7" />
    </svg>
  );
}

export function Starters({ folder, demo, pick }: { folder: boolean; demo: boolean; pick: (draft: string) => void }) {
  const options = demo
    ? [
        { icon: ListChecks, title: 'Packing list', text: "Make a packing list for today's train trip." },
        folder
          ? { icon: CalendarDays, title: 'Today', text: 'What’s due today?' }
          : { icon: Bookmark, title: 'Memory', text: 'Remember I prefer direct trains.' },
        { icon: AlarmClock, title: 'Reminder', text: 'Remind me in 5 minutes to pack my phone charger.' },
      ]
    : folder
      ? [
          { icon: History, title: 'Catch me up', text: 'What’s changed in this folder recently? Point me to the sources.' },
          { icon: Search, title: 'Find a decision', text: 'What did we decide about ' },
          { icon: ArrowUpRight, title: 'Next steps', text: 'Look at the shared work in this folder. What’s one useful next step and why?' },
        ]
      : [
          { icon: ListChecks, title: 'Plan', text: 'Help me make a realistic plan for ' },
          { icon: Signpost, title: 'Decide', text: 'Help me think through the tradeoffs between ' },
          { icon: Dice5, title: 'Surprise me', text: '' },
        ];
  return (
    <div className="starters flex flex-wrap justify-center gap-2" aria-label="Conversation starters">
      {options.map(({ icon: Icon, title, text }) => (
        <button
          type="button"
          key={title}
          className="inline-flex min-h-10 items-center gap-2 rounded-full border border-line bg-surface/50 px-3 text-xs font-medium text-soft transition hover:border-edge hover:bg-surface sm:px-4"
          onClick={() => pick(text || ideas[Math.floor(Math.random() * ideas.length)])}
        >
          <Icon size={16} aria-hidden="true" />
          {title}
        </button>
      ))}
    </div>
  );
}
