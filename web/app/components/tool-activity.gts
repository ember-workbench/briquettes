import Component from '@glimmer/component';
import type { TOC } from '@ember/component/template-only';
import { on } from '@ember/modifier';
import { cached } from '@glimmer/tracking';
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
  if (!text.trim().startsWith('{') && !text.trim().startsWith('[')) {
    return text;
  }
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}
type ToolValueView =
  | { text: string; fields?: never }
  | { fields: { label: string; value: ToolValueView }[]; text?: never };

function isCommandReceipt(value: unknown): boolean {
  return (
    value !== null &&
    typeof value === 'object' &&
    'handle' in value &&
    'status' in value &&
    'output' in value
  );
}

function isTextEnvelope(value: object): value is { type: 'text'; text: string } {
  return (
    'type' in value && value.type === 'text' && 'text' in value && typeof value.text === 'string'
  );
}

function toolValue(value: unknown, decodeJSON = false, depth = 0): ToolValueView {
  const candidate =
    typeof value === 'string' && depth < MAX_EXPANSION_DEPTH ? parseContainer(value) : value;
  const decoded = decodeJSON || isCommandReceipt(candidate) ? candidate : value;
  if (decoded !== null && typeof decoded === 'object' && depth < MAX_EXPANSION_DEPTH) {
    const expanded = expandToolValue(decoded, depth + 1);
    if (expanded) {
      return expanded;
    }
  }
  return { text: typeof decoded === 'string' ? decoded : (JSON.stringify(decoded, null, 2) ?? '') };
}

function expandToolValue(value: object, depth: number): ToolValueView | undefined {
  const entries = Object.entries(value);
  const first = entries[0];
  if (entries.length === 1 && first && ToolField.valueFor(first[0])?.decodesNestedOutput) {
    return toolValue(first[1], true, depth);
  }
  if (entries.length === 2 && isTextEnvelope(value)) {
    return toolValue(value.text, false, depth);
  }
  if (entries.length) {
    return {
      fields: entries.map(([key, nested]) => ({
        label: Array.isArray(value) ? 'Item ' + (Number(key) + 1) : key,
        value: toolValue(nested, ToolField.valueFor(key)?.decodesNestedOutput, depth),
      })),
    };
  }
}

const ToolValue: TOC<{ Args: { value: ToolValueView } }> = <template>
  {{#if @value.fields}}
    <dl class='tool-fields'>
      {{#each @value.fields as |field|}}
        <div class='tool-field'>
          <dt>{{field.label}}</dt>
          <dd>
            <ToolValue @value={{field.value}} />
          </dd>
        </div>
      {{/each}}
    </dl>
  {{else}}
    <div class='tool-value'>
      <CopyText @text={{@value.text}} />
      <pre>{{@value.text}}</pre>
    </div>
  {{/if}}
</template>;
export default class ToolActivity extends Component<{
  Args: { entry: TranscriptEntry; open: boolean; change: (open: boolean) => void };
}> {
  toggle = (event: Event) => {
    const open = (event.currentTarget as HTMLDetailsElement).open;
    if (open !== this.args.open) {
      this.args.change(open);
    }
  };
  @cached get output() {
    const payload = parseContainer(this.args.entry.text);
    if (
      payload === null ||
      typeof payload !== 'object' ||
      Array.isArray(payload) ||
      !Object.keys(payload).length
    ) {
      return { value: toolValue(payload) };
    }
    const hasSections = ToolField.Arguments.value in payload || ToolField.Response.value in payload;
    const sections = Object.entries(payload).flatMap(([key, value]) => {
      const field = ToolField.valueFor(key);
      if (hasSections && (field === ToolField.ID || field === ToolField.Name)) {
        return [];
      }
      return [
        {
          value: toolValue(value, field === ToolField.Response),
          label: field?.sectionLabel ?? key,
        },
      ];
    });
    return { sections };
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
          {{#if this.output.sections}}
            {{#each this.output.sections as |item|}}
              <section aria-label={{item.label}}>
                <h4>{{item.label}}</h4>
                <ToolValue @value={{item.value}} />
              </section>
            {{/each}}
          {{else if this.output.value}}
            <ToolValue @value={{this.output.value}} />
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
