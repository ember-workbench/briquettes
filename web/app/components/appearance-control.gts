import Component from '@glimmer/component';
import { registerDestructor } from '@ember/destroyable';
import { on } from '@ember/modifier';
import { tracked } from '@glimmer/tracking';
import { Monitor, Moon, Sun } from 'lucide';
import { Icon } from './ui';

type AppearanceState = { systemSelected: boolean; nextIsLight: boolean };

declare global {
  interface Window {
    briquettesAppearance?: {
      readonly state: AppearanceState;
      useSystem(): void;
      toggle(): void;
      subscribe(notify: () => void): () => void;
    };
  }
}

export default class AppearanceControl extends Component {
  @tracked state = globalThis.window?.briquettesAppearance?.state;

  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    const appearance = globalThis.window?.briquettesAppearance;
    if (!appearance) {
      return;
    }
    const unsubscribe = appearance.subscribe(() => {
      this.state = appearance.state;
    });
    registerDestructor(this, unsubscribe);
  }

  get toggleIcon() {
    return this.state?.nextIsLight ? Sun : Moon;
  }

  get toggleLabel() {
    return this.state?.nextIsLight ? 'Use the light theme' : 'Use the dark theme';
  }

  useSystem = () => window.briquettesAppearance?.useSystem();
  toggleTheme = () => window.briquettesAppearance?.toggle();

  <template>
    <div class='appearance-control' role='group' aria-label='Appearance'>
      <button
        type='button'
        title='Use system theme'
        aria-label='Use system theme'
        aria-pressed={{if this.state.systemSelected 'true' 'false'}}
        {{on 'click' this.useSystem}}
      >
        <Icon @icon={{Monitor}} @size={{16}} />
      </button>
      <button
        type='button'
        title={{this.toggleLabel}}
        aria-label={{this.toggleLabel}}
        {{on 'click' this.toggleTheme}}
      >
        <Icon @icon={{this.toggleIcon}} @size={{16}} />
      </button>
    </div>
  </template>
}
