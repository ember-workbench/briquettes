import { Enum } from '@real-enums/core';
import type { components } from './schema';

export const HITL = 'https://kagent.dev/extensions/hitl/v1';
const MAX_QUESTIONS = 32;
const MAX_QUESTION_ID_BYTES = 4096;
const MAX_QUESTION_BYTES = 65536;
const encoder = new TextEncoder();

export class QuestionPayloadType extends Enum {
  static readonly Request = QuestionPayloadType.of('ask_user_request');
  static readonly Response = QuestionPayloadType.of('ask_user_response');
}

type ProviderQuestion = { question: string; multiple: boolean; choices?: string[] };
type QuestionRequest = { type: string; id: string; questions: ProviderQuestion[] };
type QuestionView = Pick<components['schemas']['TaskView'], 'question' | 'input_unsupported'>;

function isQuestion(question: ProviderQuestion | null) {
  if (
    !question ||
    typeof question.question !== 'string' ||
    typeof question.multiple !== 'boolean'
  ) {
    return false;
  }
  const { choices } = question;
  return (
    choices === undefined || (Array.isArray(choices) && choices.every((c) => typeof c === 'string'))
  );
}

function isQuestionRequest(payload: Partial<QuestionRequest>): payload is QuestionRequest {
  if (payload.type !== QuestionPayloadType.Request.value || typeof payload.id !== 'string') {
    return false;
  }
  if (encoder.encode(payload.id).length > MAX_QUESTION_ID_BYTES) {
    return false;
  }

  const { questions } = payload;
  return (
    Array.isArray(questions) &&
    questions.length > 0 &&
    questions.length <= MAX_QUESTIONS &&
    questions.every(isQuestion) &&
    encoder.encode(JSON.stringify(payload)).length <= MAX_QUESTION_BYTES
  );
}

/** Project a supported request, or mark the supplied input action as unsupported. */
export function questionView(metadata?: Record<string, unknown>): QuestionView {
  const payload = metadata?.[HITL] as Partial<QuestionRequest> | undefined;
  if (!payload) {
    return {};
  }
  if (!isQuestionRequest(payload)) {
    return { input_unsupported: true };
  }
  return {
    question: {
      id: payload.id,
      questions: payload.questions.map(({ question, choices, multiple }) => ({
        text: question,
        choices: choices ?? [],
        multiple,
      })),
    },
  };
}
