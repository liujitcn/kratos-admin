import { getCurrentInstance, onBeforeUnmount, ref } from "vue";

/** 语音识别结果的最小结构，便于在不同浏览器实现间复用。 */
export type SpeechResultList = ArrayLike<{
  0?: {
    transcript: string;
  };
  isFinal?: boolean;
  length: number;
}>;

/** 语音识别错误的最小结构，兼容浏览器事件和不支持错误。 */
export type SpeechRecognitionError = {
  code?: number;
  error?: string;
  message?: string;
};

type SpeechRecognitionResultEvent = {
  results: SpeechResultList;
  resultIndex: number;
};

type SpeechRecognitionInstance = {
  continuous: boolean;
  interimResults: boolean;
  lang: string;
  onstart: (() => void) | null;
  onend: (() => void) | null;
  onerror: ((error: SpeechRecognitionError) => void) | null;
  onresult: ((event: SpeechRecognitionResultEvent) => void) | null;
  start: () => void;
  stop: () => void;
};

type SpeechRecognitionConstructor = new () => SpeechRecognitionInstance;

type SpeechRecognitionWindow = Window & {
  SpeechRecognition?: SpeechRecognitionConstructor;
  webkitSpeechRecognition?: SpeechRecognitionConstructor;
};

type SpeechRecognitionOptions = {
  /** 识别错误回调。 */
  onError?: (error: SpeechRecognitionError) => void;
  /** 识别开始回调。 */
  onStart?: () => void;
  /** 识别结束回调。 */
  onEnd?: (text: string) => void;
  /** 识别结果回调。 */
  onResult?: (text: string) => void;
  /** 浏览器识别语言，由宿主按当前区域注入。 */
  locale?: string;
};

/** 增量累积语音识别结果，避免连续模式下 interim 结果重复计入已确认文本。 */
export function accumulateSpeechResultText(
  results: SpeechResultList,
  resultIndex: number,
  previousFinalText: string
): { finalText: string; text: string } {
  let finalText = previousFinalText;
  let interimText = "";
  for (let index = resultIndex; index < results.length; index++) {
    const result = results[index];
    const transcript = result?.[0]?.transcript ?? "";
    if (result?.isFinal) {
      finalText += transcript;
    } else {
      interimText += transcript;
    }
  }
  // Chrome 连续模式下 interim 结果会累计包含已确认的 final 文本，去除重复前缀。
  if (interimText && finalText && interimText.startsWith(finalText)) {
    interimText = interimText.slice(finalText.length);
  }
  return { finalText, text: finalText + interimText };
}

/** useSpeechRecognition 创建浏览器语音识别实例，并统一结果、状态和卸载处理。 */
export function useSpeechRecognition({ onError, onStart, onEnd, onResult, locale = "zh-CN" }: SpeechRecognitionOptions = {}) {
  const loading = ref(false);
  const value = ref("");
  let recognition: SpeechRecognitionInstance | null = null;
  let recognitionSession = 0;
  let finalText = "";
  let startGuardTimer: ReturnType<typeof setTimeout> | null = null;
  let startAcknowledged = false;

  /** 清除识别启动守卫定时器。 */
  function clearStartGuard() {
    if (startGuardTimer) {
      clearTimeout(startGuardTimer);
      startGuardTimer = null;
    }
  }

  /** 获取当前浏览器支持的语音识别构造函数。 */
  function resolveRecognitionConstructor() {
    if (typeof window === "undefined") return undefined;
    const speechWindow = window as SpeechRecognitionWindow;
    return speechWindow.SpeechRecognition ?? speechWindow.webkitSpeechRecognition;
  }

  /** 开始一次语音识别。 */
  function start() {
    if (loading.value) return;
    const RecognitionConstructor = resolveRecognitionConstructor();
    if (!RecognitionConstructor) {
      onError?.({ code: -1, message: "core.speech.error.unsupported" });
      return;
    }

    const nextRecognition = new RecognitionConstructor();
    const currentSession = ++recognitionSession;
    recognition = nextRecognition;
    finalText = "";
    const isCurrentRecognition = () => recognition === nextRecognition && recognitionSession === currentSession;
    nextRecognition.continuous = true;
    nextRecognition.interimResults = true;
    nextRecognition.lang = locale;
    nextRecognition.onstart = () => {
      if (!isCurrentRecognition()) return;
      startAcknowledged = true;
      clearStartGuard();
      loading.value = true;
      value.value = "";
      onStart?.();
    };
    nextRecognition.onresult = event => {
      if (!isCurrentRecognition()) return;
      const accumulated = accumulateSpeechResultText(event.results, event.resultIndex, finalText);
      finalText = accumulated.finalText;
      value.value = accumulated.text;
      onResult?.(value.value);
    };
    nextRecognition.onerror = error => {
      if (!isCurrentRecognition()) return;
      clearStartGuard();
      loading.value = false;
      recognition = null;
      onError?.(error);
    };
    nextRecognition.onend = () => {
      if (!isCurrentRecognition()) return;
      clearStartGuard();
      loading.value = false;
      recognition = null;
      onEnd?.(value.value);
    };

    loading.value = true;
    startAcknowledged = false;
    try {
      nextRecognition.start();
    } catch (error) {
      if (!isCurrentRecognition()) return;
      clearStartGuard();
      loading.value = false;
      recognition = null;
      onError?.({
        code: -2,
        message: error instanceof Error ? error.message : String(error)
      });
      return;
    }
    // 无麦克风或权限被静默拒绝时，部分浏览器不触发 onerror/onend，超时复位避免录音按钮与发送按钮永久禁用。
    clearStartGuard();
    startGuardTimer = setTimeout(() => {
      startGuardTimer = null;
      if (!isCurrentRecognition() || startAcknowledged) return;
      recognitionSession++;
      loading.value = false;
      recognition = null;
      onError?.({ code: -3, message: "core.speech.error.start_timeout" });
    }, 5000);
  }

  /** 停止当前语音识别。 */
  function stop() {
    clearStartGuard();
    const currentRecognition = recognition;
    if (!currentRecognition) return;
    recognition = null;
    recognitionSession++;
    loading.value = false;
    onEnd?.(value.value);
    currentRecognition.stop();
  }

  if (getCurrentInstance()) {
    onBeforeUnmount(() => {
      clearStartGuard();
      const currentRecognition = recognition;
      recognition = null;
      recognitionSession++;
      loading.value = false;
      currentRecognition?.stop();
    });
  }

  return {
    loading,
    start,
    stop,
    value
  };
}
