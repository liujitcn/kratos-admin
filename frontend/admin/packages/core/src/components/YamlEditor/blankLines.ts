import { EditorState } from "@codemirror/state";

/** 只清理整份 YAML 的首尾空行，把删除合并到粘贴操作中，保留光标位置和撤销记录。 */
export const trimYamlBlankLines = EditorState.transactionFilter.of(transaction => {
  if (!transaction.isUserEvent("input.paste") && !transaction.isUserEvent("yaml.trim")) return transaction;

  const doc = transaction.newDoc;
  let first = 1;
  let last = doc.lines;
  while (first <= last && !doc.line(first).text.trim()) first++;
  while (last >= first && !doc.line(last).text.trim()) last--;
  if (first === 1 && last === doc.lines) return transaction;

  const changes =
    first > last
      ? { from: 0, to: doc.length }
      : [
          { from: 0, to: doc.line(first).from },
          { from: doc.line(last).to, to: doc.length }
        ];
  return [transaction, { changes, sequential: true }];
});
