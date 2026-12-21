import Route from '@ember/routing/route';
export default class TeamRoute extends Route {
  model({ id }: { id: string }) {
    return { id };
  }
}
