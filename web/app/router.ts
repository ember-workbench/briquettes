import EmberRouter from '@embroider/router';
export default class Router extends EmberRouter {
  location = 'history';
  rootURL = '/';
}
Router.map(function () {
  this.route('conversations');
  this.route('new-conversation', { path: '/conversations/new' });
  this.route('conversation', { path: '/conversations/:id' }, function () {
    this.route('turn', { path: '/turns/:task' });
  });
  this.route('work-items');
  this.route('work-item', { path: '/work-items/:id' });
  this.route('not-found', { path: '/*path' });
});
