import Route from '@ember/routing/route';
export default class AgentRoute extends Route {
  model({ id }: { id: string }) {
    return { id };
  }
}
