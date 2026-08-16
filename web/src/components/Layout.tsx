import { useEffect, useMemo, useState } from 'react';
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom';
import {
  Activity, BookOpenCheck, Braces, Command, Database, GitBranch, History,
  LayoutDashboard, Menu, Moon, Play, Search, Settings,
  Sun, TestTubeDiagonal, X,
} from 'lucide-react';
import { api } from '../api/client';
import { useResource } from '../hooks/useResource';
import { Modal } from './Modal';

type Theme = 'light' | 'dark';

const navSections = [
  { label: '', items: [{ to: '/', label: 'Overview', icon: LayoutDashboard }] },
  { label: 'Operate', items: [
    { to: '/commands', label: 'Command Runner', icon: Command },
    { to: '/validations', label: 'Validations', icon: BookOpenCheck },
    { to: '/runs', label: 'Runs & History', icon: History },
  ] },
  { label: 'Build', items: [
    { to: '/emulator', label: 'OutputFSM Studio', icon: Braces },
    { to: '/repositories', label: 'Repositories', icon: GitBranch },
  ] },
  { label: 'Inventory', items: [{ to: '/inventory', label: 'Devices', icon: Database }] },
  { label: 'Platform', items: [{ to: '/settings', label: 'Settings', icon: Settings }] },
];

const routeTitles: Record<string, [string, string]> = {
  '/': ['Home', 'Overview'], '/inventory': ['Inventory', 'Devices'], '/commands': ['Operate', 'Command Runner'],
  '/validations': ['Operate', 'Validations'], '/runs': ['Operate', 'Runs & History'], '/emulator': ['Build', 'OutputFSM Studio'],
  '/repositories': ['Build', 'Repositories'], '/settings': ['Platform', 'Settings'],
};

const commands = [
  { label: 'Open Overview', path: '/', icon: LayoutDashboard }, { label: 'Run commands', path: '/commands', icon: Play },
  { label: 'Browse devices', path: '/inventory', icon: Database }, { label: 'Open validation catalog', path: '/validations', icon: TestTubeDiagonal },
  { label: 'Inspect run history', path: '/runs', icon: Activity }, { label: 'Build emulated output', path: '/emulator', icon: Braces },
  { label: 'Sync repositories', path: '/repositories', icon: GitBranch }, { label: 'Configure OpenNV', path: '/settings', icon: Settings },
];

export function Layout() {
  const location = useLocation();
  const navigate = useNavigate();
  const [navOpen, setNavOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [activeCommand, setActiveCommand] = useState(0);
  const [theme, setTheme] = useState<Theme>(() => (localStorage.getItem('opennv-theme') as Theme | null) ?? 'light');
  const apiStatus = useResource(() => api.status());

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem('opennv-theme', theme);
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', theme === 'dark' ? '#111820' : '#f2f2f3');
  }, [theme]);
  useEffect(() => setNavOpen(false), [location.pathname]);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') { event.preventDefault(); setPaletteOpen(true); }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
  useEffect(() => setActiveCommand(0), [paletteOpen, query]);

  const title = Object.entries(routeTitles).find(([path]) => path !== '/' && location.pathname.startsWith(path))?.[1] ?? routeTitles['/'];
  const filteredCommands = useMemo(() => commands.filter((item) => item.label.toLowerCase().includes(query.toLowerCase())), [query]);
  const go = (path: string) => { navigate(path); setPaletteOpen(false); setQuery(''); };
  const onPaletteKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      setActiveCommand((index) => Math.min(index + 1, Math.max(filteredCommands.length - 1, 0)));
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      setActiveCommand((index) => Math.max(index - 1, 0));
    } else if (event.key === 'Enter' && filteredCommands[activeCommand]) {
      event.preventDefault();
      go(filteredCommands[activeCommand].path);
    }
  };
  const modeLabel = apiStatus.error ? 'OFFLINE' : apiStatus.data?.mode === 'demo' ? 'DEMO' : apiStatus.data ? 'LIVE' : 'CHECKING';
  const healthLabel = apiStatus.error ? 'API unavailable' : apiStatus.data ? `API reachable · ${apiStatus.data.latencyMs} ms` : 'Checking API';
  const healthTitle = apiStatus.error
    ? apiStatus.error.message
    : apiStatus.data
      ? `${apiStatus.data.baseUrl ?? 'Typed local demo adapter'} · checked ${new Date(apiStatus.data.checkedAt).toLocaleTimeString()}`
      : 'No health result yet';

  return <div className="app-shell">
    <a className="skip-link" href="#main-content">Skip to content</a>
    <header className="app-header">
      <button className="btn btn-icon mobile-menu" aria-label={navOpen ? 'Close navigation' : 'Open navigation'} aria-expanded={navOpen} onClick={() => setNavOpen((open) => !open)}>{navOpen ? <X size={17} /> : <Menu size={17} />}</button>
      <NavLink to="/" className="brand" aria-label="OpenNV home">
        <img className="logo logo--light" src="/assets/opennv-logo-primary.png" alt="OpenNV" />
        <img className="logo logo--dark" src="/assets/opennv-logo-dark.png" alt="OpenNV" />
      </NavLink>
      <span className={`environment environment--${modeLabel.toLowerCase()}`}>{modeLabel}</span>
      <button className="global-search" aria-label="Search pages and actions" onClick={() => setPaletteOpen(true)}><Search size={14} /><span>Search pages and actions…</span><kbd>⌘K</kbd></button>
      <div className="header-spacer" />
      <button className={`system-health${apiStatus.error ? ' system-health--error' : ''}`} title={healthTitle} onClick={apiStatus.reload} aria-label={`${healthLabel}. Check again.`}><i />{healthLabel}</button>
      <button className="btn btn-icon" aria-label={`Use ${theme === 'light' ? 'dark' : 'light'} theme`} onClick={() => setTheme((value) => value === 'light' ? 'dark' : 'light')}>{theme === 'light' ? <Moon size={16} /> : <Sun size={16} />}</button>
    </header>
    <div className="app-body">
      {navOpen && <button className="nav-scrim" aria-label="Close navigation" onClick={() => setNavOpen(false)} />}
      <nav className={`side-nav${navOpen ? ' is-open' : ''}`} aria-label="Primary navigation">
        {navSections.map((section) => <div className="nav-section" key={section.label || 'home'}>
          {section.label && <div className="nav-section__label">{section.label}</div>}
          {section.items.map(({ to, label, icon: Icon }) => <NavLink key={to} to={to} end={to === '/'} className={({ isActive }) => `nav-item${isActive ? ' is-active' : ''}`}><span className="nav-mark" /><Icon size={15} strokeWidth={1.5} />{label}</NavLink>)}
        </div>)}
        <div className="nav-foot"><span>OpenNV Console</span><code>v0.1.0</code></div>
      </nav>
      <div className="main-column">
        <div className="context-bar"><span>{title[0]} <b>/</b> <strong>{title[1]}</strong></span><span className="context-spacer" />{apiStatus.data?.mode === 'demo' && <span className="context-chip context-chip--demo">Synthetic demo data · not production evidence</span>}</div>
        <main id="main-content" tabIndex={-1}><Outlet /></main>
      </div>
    </div>
    {paletteOpen && <Modal title="Search OpenNV" onClose={() => setPaletteOpen(false)} wide>
      <div className="command-search"><Search size={17} /><input autoFocus value={query} onChange={(event) => setQuery(event.target.value)} onKeyDown={onPaletteKeyDown} placeholder="Search pages and actions" aria-label="Search pages and actions" aria-describedby="command-search-hint" /></div>
      <small id="command-search-hint" className="command-search-hint">Use Up/Down to choose, Enter to open, and Escape to close.</small>
      <div className="command-results">{filteredCommands.map(({ label, path, icon: Icon }, index) => <button key={path} className={index === activeCommand ? 'is-active' : ''} onMouseEnter={() => setActiveCommand(index)} onFocus={() => setActiveCommand(index)} onClick={() => go(path)}><Icon size={16} /><span>{label}</span><code>{path}</code></button>)}{filteredCommands.length === 0 && <p>No matching pages or actions.</p>}</div>
    </Modal>}
  </div>;
}
