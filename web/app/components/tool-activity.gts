import Component from '@glimmer/component';
import { on } from '@ember/modifier';
import { Enum } from '@real-enums/core';
import type { TranscriptEntry } from '../transcript-entry';
import { CopyText, Icon } from './ui';
import { Terminal } from 'lucide';
const MAX_EXPANSION_DEPTH = 12;

class ToolField extends Enum {
  static readonly Arguments = ToolField.of('args', 'Arguments');
  static readonly Response = ToolField.of('response', 'Result');
  static readonly Result = ToolField.of('result');
  static readonly ID = ToolField.of('id');
  static readonly Name = ToolField.of('name');

  constructor(
    value: string,
    readonly sectionLabel?: string,
  ) {
    super(value);
  }

  get decodesNestedOutput() {
    return this === ToolField.Response || this === ToolField.Result;
  }
}

function parseContainer(text: string): unknown {
  if (!text.trim().startsWith('{') && !text.trim().startsWith('[')) return text;
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}
class ToolValue extends Component<{
  Args: { value: unknown; depth?: number; decodeJSON?: boolean };
}> {
  get depth() {
    return this.args.depth ?? 0;
  }
  get decoded(): unknown {
    const value = this.args.value;
    const candidate =
      typeof value === 'string' && this.depth < MAX_EXPANSION_DEPTH ? parseContainer(value) : value;
    const receipt =
      candidate !== null &&
      typeof candidate === 'object' &&
      'handle' in candidate &&
      'status' in candidate &&
      'output' in candidate;
    return this.args.decodeJSON || receipt ? candidate : value;
  }
  get fields() {
    const decoded = this.decoded;
    if (decoded === null || typeof decoded !== 'object' || this.depth >= MAX_EXPANSION_DEPTH)
      return;
    const entries = Object.entries(decoded);
    if (!entries.length) return;
    return entries.map(([key, value]) => ({
      label: Array.isArray(decoded) ? 'Item ' + (Number(key) + 1) : key,
      value,
      decode: ToolField.valueFor(key)?.decodesNestedOutput ?? false,
    }));
  }
  get unwrap() {
    const fields = this.fields;
    const field = fields?.[0];
    if (fields?.length === 1 && field?.decode) return { value: field.value, decode: true };
    if (
      this.decoded &&
      typeof this.decoded === 'object' &&
      'type' in this.decoded &&
      this.decoded.type === 'text' &&
      'text' in this.decoded &&
      typeof this.decoded.text === 'string' &&
      fields?.length === 2
    )
      return { value: this.decoded.text, decode: false };
    return;
  }
  get nextDepth() {
    return this.depth + 1;
  }
  get text() {
    return typeof this.decoded === 'string'
      ? this.decoded
      : (JSON.stringify(this.decoded, null, 2) ?? '');
  }
  <template>
    {{#if this.unwrap}}
      <ToolValue
        @value={{this.unwrap.value}}
        @depth={{this.nextDepth}}
        @decodeJSON={{this.unwrap.decode}}
      />
    {{else if this.fields}}
      <dl class='tool-fields'>
        {{#each this.fields as |field|}}
          <div class='tool-field'>
            <dt>{{field.label}}</dt>
            <dd>
              <ToolValue
                @value={{field.value}}
                @depth={{this.nextDepth}}
                @decodeJSON={{field.decode}}
              />
            </dd>
          </div>
        {{/each}}
      </dl>
    {{else}}
      <div class='tool-value'>
        <CopyText @text={{this.text}} />
        <pre>{{this.text}}</pre>
      </div>
    {{/if}}
  </template>
}
export default class ToolActivity extends Component<{
  Args: { entry: TranscriptEntry; open: boolean; change: (open: boolean) => void };
}> {
  toggle = (event: Event) => {
    const open = (event.currentTarget as HTMLDetailsElement).open;
    if (open !== this.args.open) this.args.change(open);
  };
  get sections() {
    const payload = parseContainer(this.args.entry.text);
    if (
      payload === null ||
      typeof payload !== 'object' ||
      Array.isArray(payload) ||
      !Object.keys(payload).length
    )
      return;
    const hasSections = ToolField.Arguments.value in payload || ToolField.Response.value in payload;
    return Object.entries(payload).flatMap(([key, value]) => {
      const field = ToolField.valueFor(key);
      if (hasSections && (field === ToolField.ID || field === ToolField.Name)) return [];
      return [{ value, label: field?.sectionLabel ?? key, decode: field === ToolField.Response }];
    });
  }
  get payload() {
    return parseContainer(this.args.entry.text);
  }
  <template>
    <details class='tool-entry' open={{@open}} {{on 'toggle' this.toggle}}>
      <summary>
        <Icon @icon={{Terminal}} @size={{15}} />
        Tool Activity{{#if @entry.tool_name}} - {{@entry.tool_name}}{{/if}}
        <span>Inspect</span>
      </summary>
      {{#if @open}}
        <div class='tool-content'>
          {{#if this.sections}}
            {{#each this.sections as |item|}}
              <section aria-label={{item.label}}>
                <h4>{{item.label}}</h4>
                <ToolValue @value={{item.value}} @decodeJSON={{item.decode}} />
              </section>
            {{/each}}
          {{else}}
            <ToolValue @value={{this.payload}} />
          {{/if}}
          <details class='tool-raw'>
            <summary>Raw payload</summary>
            <CopyText @text={{@entry.text}} />
            <pre aria-label='Raw tool payload'>{{@entry.text}}</pre>
          </details>
        </div>
      {{/if}}
    </details>
  </template>
}
