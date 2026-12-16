import Service, { service } from '@ember/service';
import RouterService from '@ember/routing/router-service';
import { tracked } from '@glimmer/tracking';
import { registerDestructor } from '@ember/destroyable';
export default class Navigation extends Service {
  @service declare router: RouterService;
  @tracked fragment = window.location.hash;
  @tracked carriedDraft = '';
  @tracked carriedContext = '';
  get url() {
    return this.router.currentURL || window.location.pathname + window.location.search;
  }
  get pathname() {
    return this.url.split('?')[0] || '/';
  }
  get selectedTask() {
    try {
      return this.fragment.startsWith('#task-') ? decodeURIComponent(this.fragment.slice(6)) : '';
    } catch {
      return '';
    }
  }
  constructor(...args: ConstructorParameters<typeof Service>) {
    super(...args);
    const changed = () => {
      this.fragment = window.location.hash;
    };
    window.addEventListener('hashchange', changed);
    window.addEventListener('popstate', changed);
    registerDestructor(this, () => {
      window.removeEventListener('hashchange', changed);
      window.removeEventListener('popstate', changed);
    });
  }
  go = async (href: string, replace = false) => {
    const url = new URL(href, window.location.href);
    this.fragment = url.hash;
    const path = url.pathname + url.search;
    try {
      await (replace ? this.router.replaceWith(path) : this.router.transitionTo(path));
    } catch (error) {
      // A superseding transition owns the address and its fragment.
      if (error instanceof Error && error.name === 'TransitionAborted') return;
      throw error;
    }
    if (url.hash) window.history.replaceState(window.history.state, '', path + url.hash);
  };
  click = (event: MouseEvent) => {
    const anchor = (event.target as Element).closest('a');
    if (
      !anchor ||
      event.defaultPrevented ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey ||
      anchor.target ||
      anchor.hasAttribute('download')
    )
      return;
    const url = new URL(anchor.href, window.location.href);
    if (url.origin !== window.location.origin || anchor.classList.contains('skip-link')) return;
    event.preventDefault();
    void this.go(url.href);
  };
}
