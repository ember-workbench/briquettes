import Controller from '@ember/controller';
import { tracked } from '@glimmer/tracking';
export default class ApplicationController extends Controller {
  queryParams = ['work_item_id'];
  @tracked work_item_id = '';
}
