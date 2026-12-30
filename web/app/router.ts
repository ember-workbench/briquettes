import EmberRouter from '@ember/routing/router';
import EmbroiderRouter from '@embroider/router';
import { isBrowser } from './runtime';

const WorkspaceRouter = isBrowser ? EmbroiderRouter : EmberRouter;

export default class Router extends WorkspaceRouter {
  location = 'history';
  rootURL = '/';
}
Router.map(function () {
  this.route('agents');
  this.route('repositories');
  this.route('teams');
  this.route('team', { path: '/teams/:id' });
  this.route('agent', { path: '/agents/:id' });
  this.route('new-work-item', { path: '/work-items/new' });
  this.route('work-items');
  this.route('work-item', { path: '/work-items/:id' }, function () {
    this.route('conversation', { path: '/conversations/:context_id' }, function () {
      this.route('turn', { path: '/turns/:task' });
    });
  });
  this.route('not-found', { path: '/*path' });
});
