import Application from '@ember/application';
import Resolver from 'ember-resolver';
import compatModules from '@embroider/virtual/compat-modules';
import loadInitializers from 'ember-load-initializers';
import '@ember-joinery/ember/tokens.css';
import '@ember-joinery/ember/joinery.css';
import '@ember-formwright/ember/theme.css';
import './styles/palette.css';
import './styles/app.css';
export default class App extends Application {
  modulePrefix = 'briquettes-web';
  Resolver = Resolver.withModules(compatModules);
}
loadInitializers(App, 'briquettes-web', compatModules);
