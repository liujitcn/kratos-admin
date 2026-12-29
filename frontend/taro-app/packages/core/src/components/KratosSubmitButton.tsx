import { Button } from '@tarojs/components'
import { forwardRef, useImperativeHandle, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import './KratosSubmitButton.scss'

/** KratosSubmitButtonProps 表单提交按钮属性。 */
export interface KratosSubmitButtonProps {
  /** 返回完整的提交任务，结束后自动恢复按钮。 */
  onSubmit: () => void | Promise<void>
  /** 业务条件不满足时禁止提交。 */
  disabled?: boolean
  /** 按钮样式，默认使用主操作按钮。 */
  className?: string
  /** 按钮文案或图标。 */
  children: ReactNode
}

/** KratosSubmitButtonRef 供键盘确认等入口复用同一次提交。 */
export interface KratosSubmitButtonRef {
  submit: () => Promise<void>
}

/** KratosSubmitButton 在异步提交期间保留按钮内容，阻止重复触发。 */
const KratosSubmitButton = forwardRef<KratosSubmitButtonRef, KratosSubmitButtonProps>(
  function KratosSubmitButton({ onSubmit, disabled, className = 'k-save', children }, ref) {
    const [pending, setPending] = useState(false)
    const locked = useRef(false)

    /** 在 React 重新渲染前同步加锁，覆盖同一帧的回车和点击。 */
    async function submit() {
      if (disabled || locked.current) return
      locked.current = true
      setPending(true)
      try {
        await onSubmit()
      } finally {
        locked.current = false
        setPending(false)
      }
    }

    useImperativeHandle(ref, () => ({ submit }))

    return (
      <Button
        className={`kratos-submit-button ${className}`}
        disabled={pending || disabled || undefined}
        onClick={submit}
      >
        {children}
      </Button>
    )
  },
)

export default KratosSubmitButton
