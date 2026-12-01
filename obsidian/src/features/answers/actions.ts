import { Notice, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { messageOf } from '../../api/client';
import type { AnswerActions } from '../practice/answers';

export function buildAnswerActions(plugin: RekaPlugin, sourceLeaf: WorkspaceLeaf, options: { allowOpenInTab?: boolean } = {}): AnswerActions {
  const store = plugin.store;
  return {
    read: attempt => store.speak(`feedback:${attempt}`),
    openSource: path => {
      void plugin.openSourceNote(path, sourceLeaf).catch(error => new Notice(messageOf(error)));
    },
    showLearningStatus: (path, conceptId) => {
      void plugin.openNoteTab(store.localSourcePath(path), conceptId);
    },
    showConcept: (conceptId, notePath) => {
      const concept = store.findConcept(conceptId);
      void plugin.openConceptTab(conceptId, notePath ? store.localSourcePath(notePath) : undefined, concept?.title);
    },
    openInTab: options.allowOpenInTab === false ? undefined : (attemptId, title) => {
      void plugin.openAnswerTab(attemptId, title);
    },
    chat: (evaluationId, title, attemptId, notePath, conceptId) => {
      store.stopPlayback();
      void plugin.openChatTab({ evaluation_id: evaluationId }, title, {
        attemptId,
        notePath: notePath ? store.localSourcePath(notePath) : undefined,
        conceptId,
      });
    },
    recover: () => {
      void plugin.openSyncTab(true);
    },
    openSettings: () => {
      void plugin.openSettingsTab();
    },
    rerecord: id => {
      store.rerecord(id);
      void plugin.openPracticeTab();
    },
    report: id => store.reportAnswer(id),
  };
}
