<script setup lang="ts">
// Questions the agent asks the user, one at a time, and then the answers they gave.
import { computed } from 'vue';
import type { FormAnswers } from '../bridge';
import {
  Questionnaire, QuestionnaireActions, QuestionnaireChoice, QuestionnaireChoiceDescription, QuestionnaireChoices, QuestionnaireError, QuestionnaireInput, QuestionnaireItem,
  QuestionnaireNext, QuestionnairePrevious, QuestionnaireProgress, QuestionnaireSkip, QuestionnaireSubmit, QuestionnaireTitle,
} from './components/ui/questionnaire';
import { answersTo, answerText } from './questions';
import type { TranscriptEntry } from './transcript';

const props = defineProps<{ asked: Extract<TranscriptEntry, { kind: 'questions' }> }>();
const emit = defineEmits<{ answer: [answers: FormAnswers] }>();

const items = computed(() => props.asked.questions.map(({ name, choices, required }) => ({ name, choices, required })));
function submit (event: Event) {
  event.preventDefault();
  const form = new FormData(event.target as HTMLFormElement);
  emit('answer', answersTo(props.asked.questions, (name) => form.getAll(name).map(String)));
}
const outcomeOf = (question: (typeof props.asked.questions)[number]) => (props.asked.answers ? answerText(question, props.asked.answers) ?? 'Skipped' : 'Not answered');
</script>

<template>
  <Questionnaire v-if="asked.open" :items="items" shortcuts="numbers" class="rounded-lg border border-strong p-3" aria-label="Questions from Claude Code" @submit="submit">
    <QuestionnaireProgress v-if="asked.questions.length > 1" class="text-caption text-weak" />
    <QuestionnaireItem v-for="question in asked.questions" :key="question.name" :name="question.name" :multiple="question.multiple" :required="question.required" class="gap-0">
      <QuestionnaireTitle>{{ question.text }}</QuestionnaireTitle>
      <QuestionnaireChoices>
        <QuestionnaireChoice v-for="choice in question.choices" :key="choice.value" :value="choice.value">
          {{ choice.label }}
          <QuestionnaireChoiceDescription v-if="choice.description">{{ choice.description }}</QuestionnaireChoiceDescription>
        </QuestionnaireChoice>
        <QuestionnaireInput
          v-if="!question.choices.length || question.ownAnswer"
          :type="question.type === 'number' ? 'number' : 'text'"
          :placeholder="question.choices.length ? 'Something else' : undefined"
          :aria-label="question.choices.length ? 'Something else' : question.text"
        />
      </QuestionnaireChoices>
      <QuestionnaireError />
    </QuestionnaireItem>
    <QuestionnaireActions>
      <QuestionnairePrevious />
      <QuestionnaireSkip />
      <QuestionnaireNext variant="outline" />
      <QuestionnaireSubmit />
    </QuestionnaireActions>
  </Questionnaire>
  <dl v-else class="flex flex-col gap-2 rounded-lg border border-default p-3">
    <div v-for="question in asked.questions" :key="question.name">
      <dt class="text-weak">{{ question.text }}</dt>
      <dd class="break-words">{{ outcomeOf(question) }}</dd>
    </div>
  </dl>
</template>
