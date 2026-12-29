/** KratosSubmitButtonProps 表单提交按钮属性。 */
export interface KratosSubmitButtonProps {
  /** 返回完整的提交任务，结束后自动恢复按钮。 */
  onSubmit: () => void | Promise<void>
  /** 业务条件不满足时禁止提交。 */
  disabled?: boolean
  /** 内部按钮样式，默认使用主操作按钮。 */
  buttonClass?: string
}

/** KratosSubmitButtonRef 供键盘确认等入口复用同一次提交。 */
export interface KratosSubmitButtonRef {
  submit: () => Promise<void>
}
