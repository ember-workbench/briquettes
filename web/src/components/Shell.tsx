import { WORK_ITEMS_PATH } from '../routes';
import { useEffect, useRef, useState } from 'react';
import {
  Link,
  NavLink,
  Outlet,
  useLocation,
  useNavigate,
  useOutletContext,
} from 'react-router-dom';
import * as Dialog from '@radix-ui/react-dialog';
import { Layers3, Menu, MessageSquare, Moon, Plus, X } from 'lucide-react';
import { useConversations, useWork } from '../api/query';

export function Brand() {
  return (
    <Link className="brand" to="/conversations" aria-label="Briquettes home">
      <span className="brand-mark" aria-hidden="true">
        <Moon size={25} strokeWidth={1.6} fill="currentColor" />
      </span>
      <span>
        midnight
        <span className="brand-second">
          briquettes<span className="brand-period">.</span>
        </span>
      </span>
    </Link>
  );
}
export function useWorkspace() {
  return useOutletContext<{ newConversation: () => void }>();
}
function Navigation({
  onNavigate = () => {},
  onNew,
}: {
  onNavigate?: () => void;
  onNew: () => void;
}) {
  const conversations = useConversations();
  const work = useWork();
  const recent = conversations.data?.pages.flatMap((p) => p.items).slice(0, 7) ?? [];
  return (
    <>
      <Brand />
      <button
        className="button new-button"
        onClick={() => {
          onNavigate();
          onNew();
        }}
      >
        <Plus size={17} aria-hidden="true" />
        New conversation
      </button>
      <nav className="primary-nav" aria-label="Workspace">
        <NavLink to="/conversations" onClick={onNavigate}>
          <MessageSquare size={18} aria-hidden="true" />
          Conversations
        </NavLink>
        <NavLink to={WORK_ITEMS_PATH} onClick={onNavigate}>
          <Layers3 size={18} aria-hidden="true" />
          Work items
          {work.data && (
            <span className="nav-count">
              {work.data.items.filter((i) => i.status === 'open').length}
            </span>
          )}
        </NavLink>
      </nav>
      <div className="recent-heading">RECENT CONVERSATIONS</div>
      <nav className="recent-nav" aria-label="Recent conversations">
        {recent.map((c) => (
          <NavLink key={c.id} to={`/conversations/${c.id}`} onClick={onNavigate}>
            <span className="recent-line" />
            {c.name || 'Untitled conversation'}
          </NavLink>
        ))}
        {!recent.length && <p className="sidebar-empty">Your conversations will appear here.</p>}
      </nav>
      <div className="sidebar-footer">
        <span
          className={`connection-light ${conversations.isError ? 'offline' : conversations.isSuccess ? 'online' : ''}`}
        />
        <span>
          {conversations.isError
            ? 'Briquettes unavailable'
            : conversations.isSuccess
              ? 'Connected to Briquettes'
              : 'Connecting to Briquettes'}
        </span>
        <span className="footer-mark">MR</span>
      </div>
    </>
  );
}
export function Shell() {
  const [menu, setMenu] = useState(false);
  const menuTrigger = useRef<HTMLButtonElement>(null);
  const location = useLocation();
  const navigate = useNavigate();
  useEffect(() => {
    setMenu(false);
  }, [location.pathname]);
  const onNew = () => navigate('/conversations/new');
  return (
    <div className="app-shell">
      <a href="#main-content" className="skip-link">
        Skip to content
      </a>
      <aside className="sidebar">
        <Navigation onNew={onNew} />
      </aside>
      <div className="app-main">
        <header className="mobile-header">
          <Brand />
          <button
            className="icon-button"
            ref={menuTrigger}
            aria-label="Open navigation"
            onClick={() => setMenu(true)}
          >
            <Menu size={22} />
          </button>
        </header>
        <main id="main-content" tabIndex={-1}>
          <Outlet context={{ newConversation: onNew }} />
        </main>
      </div>
      <Dialog.Root open={menu} onOpenChange={setMenu}>
        <Dialog.Portal>
          <Dialog.Overlay className="dialog-overlay" />
          <Dialog.Content
            className="mobile-navigation"
            onCloseAutoFocus={(event) => {
              event.preventDefault();
              menuTrigger.current?.focus();
            }}
          >
            <Dialog.Title className="sr-only">Workspace navigation</Dialog.Title>
            <Dialog.Description className="sr-only">
              Navigate conversations and work items.
            </Dialog.Description>
            <Dialog.Close className="icon-button drawer-close" aria-label="Close navigation">
              <X size={20} />
            </Dialog.Close>
            <Navigation onNew={onNew} onNavigate={() => setMenu(false)} />
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  );
}
