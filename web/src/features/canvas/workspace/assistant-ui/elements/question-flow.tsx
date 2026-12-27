import {
  useCallback,
  useId,
  useRef,
  useState,
  type ComponentProps,
} from "react";
import { CircleHelp } from "lucide-react";
import { useIsomorphicLayoutEffect } from "../utils/useIsomorphicLayoutEffect";
import { cn } from "@/shared/lib/utils";
import { OptionList, type OptionListOption } from "./option-list";
import { ghostButton, mono, paper } from "./surfaces";
import { useReceiptFocus } from "./receipt-focus";

export interface QuestionFlowStep {
  id: string;
  question: string;
  description?: string | undefined;
  options: readonly OptionListOption[];
  selectionMode?: "single" | "multiple" | undefined;
  minSelections?: number | undefined;
  maxSelections?: number | undefined;
}

interface QuestionFlowProps extends Omit<
  ComponentProps<"div">,
  "children" | "defaultValue" | "onSubmit"
> {
  steps: readonly QuestionFlowStep[];
  defaultValue?: Readonly<Record<string, readonly string[]>> | undefined;
  onComplete?:
    | ((answers: Record<string, string[]>) => void | Promise<void>)
    | undefined;
  completeLabel?: string | undefined;
  choice?: Readonly<Record<string, readonly string[]>> | undefined;
  /** 允许用户在预设选项之外直接输入自定义回答。 */
  allowCustomInput?: boolean | undefined;
  customInputPlaceholder?: string | undefined;
}

export function QuestionFlow({
  steps,
  defaultValue,
  onComplete,
  completeLabel = "提交",
  choice,
  allowCustomInput = false,
  customInputPlaceholder = "输入你的其他想法…",
  className,
  ...props
}: QuestionFlowProps) {
  const [stepIndex, setStepIndex] = useState(0);
  const [answers, setAnswers] = useState<Record<string, string[]>>(() => {
    const initial: Record<string, string[]> = {};
    for (const [id, value] of Object.entries(defaultValue ?? {})) {
      initial[id] = [...value];
    }
    return initial;
  });
  const [confirmedAnswers, setConfirmedAnswers] = useState<
    Record<string, string[]> | undefined
  >();
  const [isCompleting, setIsCompleting] = useState(false);
  const [customOpen, setCustomOpen] = useState(false);
  const [customText, setCustomText] = useState("");
  const questionPrefix = useId();
  const optionListRef = useRef<HTMLDivElement>(null);
  const { receiptRef, focusHandlers } = useReceiptFocus<HTMLDivElement>(props);
  const forwardedRef = props.ref;
  const setReceiptRef = useCallback(
    (node: HTMLDivElement | null) => {
      receiptRef.current = node;
      if (typeof forwardedRef === "function") return forwardedRef(node);
      if (forwardedRef && typeof forwardedRef === "object")
        (forwardedRef as { current: HTMLDivElement | null }).current = node;
      return undefined;
    },
    [forwardedRef, receiptRef],
  );
  const currentIndex = Math.min(stepIndex, Math.max(0, steps.length - 1));
  const currentStep = steps[currentIndex];
  const previousStepId = useRef(currentStep?.id);

  useIsomorphicLayoutEffect(() => {
    if (previousStepId.current === currentStep?.id) return;
    previousStepId.current = currentStep?.id;
    setCustomOpen(false);
    setCustomText("");
    optionListRef.current
      ?.querySelector<HTMLButtonElement>(
        'button:not([disabled]):not([aria-disabled="true"])',
      )
      ?.focus();
  }, [currentStep?.id]);

  const root = cn(
    paper,
    "flex w-full max-w-sm flex-col rounded-2xl p-2",
    className,
  );

  const completedChoice = choice ?? confirmedAnswers;

  if (completedChoice !== undefined) {
    return (
      <div
        {...props}
        {...focusHandlers}
        ref={setReceiptRef}
        tabIndex={-1}
        data-slot="question-flow"
        data-state="receipt"
        className={cn(root, "gap-3")}
      >
        {steps.flatMap((step) => {
          const selected = completedChoice[step.id];
          if (!selected?.length) return [];
          const optionLabels = new Map(step.options.map((option) => [option.id, option.label]));
          const labels = selected
            .map((id) => optionLabels.get(id) ?? id)
            .join(", ");
          return (
            <div key={step.id} className="flex flex-col gap-0.5 px-2 py-1">
              <span className="text-muted-foreground text-xs leading-4">
                {step.question}
              </span>
              <span className="text-foreground/80 text-[13.5px] leading-5 break-words">
                {labels}
              </span>
            </div>
          );
        })}
      </div>
    );
  }

  if (!onComplete) {
    return (
      <div
        {...props}
        {...focusHandlers}
        data-slot="question-flow"
        data-state="open"
        className={cn(root, "gap-5")}
      >
        {steps.map((step) => {
          const questionId = `${questionPrefix}-${step.id}`;
          return (
            <div key={step.id} className="flex flex-col gap-3">
              <div className="flex flex-col gap-0.5 px-2 pt-1">
                <p
                  id={questionId}
                  className="text-[13.5px] leading-5 font-medium"
                >
                  {step.question}
                </p>
                {step.description ? (
                  <p className="text-muted-foreground text-xs leading-4">
                    {step.description}
                  </p>
                ) : null}
              </div>
              <OptionList
                aria-labelledby={questionId}
                options={step.options}
                className="max-w-none border-0 bg-transparent p-0 dark:bg-transparent"
              />
            </div>
          );
        })}
      </div>
    );
  }

  if (!currentStep) {
    return (
      <div
        {...props}
        {...focusHandlers}
        data-slot="question-flow"
        data-state="open"
        className={root}
      />
    );
  }

  const questionId = `${questionPrefix}-${currentStep.id}`;
  const currentAnswer = answers[currentStep.id];
  const finalStep = currentIndex === steps.length - 1;

  const confirm = (ids: string[]) => {
    const nextAnswers = { ...answers, [currentStep.id]: ids };
    if (!finalStep) {
      setAnswers(nextAnswers);
      setStepIndex(currentIndex + 1);
      return;
    }
    const stepIds = new Set(steps.map((step) => step.id));
    const completedAnswers = Object.fromEntries(
      Object.entries(nextAnswers).filter(([id]) => stepIds.has(id)),
    );
    setIsCompleting(true);
    try {
      return Promise.resolve(onComplete(completedAnswers)).then(
        () => {
          setAnswers(nextAnswers);
          setConfirmedAnswers(completedAnswers);
        },
        (error) => {
          setIsCompleting(false);
          throw error;
        },
      );
    } catch (error) {
      setIsCompleting(false);
      return Promise.reject(error);
    }
  };

  const submitCustom = () => {
    const trimmed = customText.trim();
    if (!trimmed || isCompleting) return;
    void confirm([trimmed]);
  };

  return (
    <div
      {...props}
      {...focusHandlers}
      data-slot="question-flow"
      data-state="open"
      className={cn(root, "gap-2.5")}
    >
      {steps.length > 1 ? (
        <>
          <div className="flex items-center justify-between gap-3 px-2 pt-1">
            <span className={cn(mono, "text-muted-foreground tabular-nums")}>
              {currentIndex + 1} / {steps.length}
            </span>
            {currentIndex > 0 ? (
              <button
                type="button"
                disabled={isCompleting}
                onClick={() => setStepIndex(currentIndex - 1)}
                className={cn(
                  ghostButton,
                  "h-7 px-2.5 text-xs font-medium",
                  isCompleting && "cursor-default opacity-40",
                )}
              >
                上一步
              </button>
            ) : null}
          </div>
          <div
            role="progressbar"
            aria-valuenow={currentIndex + 1}
            aria-valuemin={1}
            aria-valuemax={steps.length}
            aria-valuetext={`第 ${currentIndex + 1} 题，共 ${steps.length} 题`}
            className="bg-foreground/[0.08] inset-ring-border mx-2 h-[3px] overflow-hidden rounded-full inset-ring forced-colors:outline"
          >
            <div
              style={{ width: `${((currentIndex + 1) / steps.length) * 100}%` }}
              className="bg-foreground/80 h-full transition-[width] duration-200 forced-color-adjust-none motion-reduce:transition-none"
            />
          </div>
        </>
      ) : null}
      <div className="flex items-start gap-2 px-2">
        <CircleHelp aria-hidden="true" className="text-muted-foreground mt-0.5 size-4 shrink-0 opacity-80" />
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <p id={questionId} className="text-[13.5px] leading-5 font-medium">
            {currentStep.question}
          </p>
          {currentStep.description ? (
            <p className="text-muted-foreground text-xs leading-4">
              {currentStep.description}
            </p>
          ) : null}
        </div>
      </div>
      <div ref={optionListRef}>
        <OptionList
          key={currentStep.id}
          aria-labelledby={questionId}
          options={currentStep.options}
          selectionMode={currentStep.selectionMode}
          defaultValue={currentAnswer}
          minSelections={currentStep.minSelections}
          maxSelections={currentStep.maxSelections}
          onConfirm={confirm}
          confirmLabel={finalStep ? completeLabel : "下一步"}
          className="max-w-none border-0 bg-transparent p-0 dark:bg-transparent"
        />
      </div>
      {allowCustomInput ? (
        <div className="px-2">
          {customOpen ? (
            <div className="flex items-center gap-1.5">
              <input
                type="text"
                aria-label="自定义回答"
                placeholder={customInputPlaceholder}
                disabled={isCompleting}
                value={customText}
                onChange={(event) => setCustomText(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") {
                    event.preventDefault();
                    submitCustom();
                  }
                }}
                className="border-foreground/15 placeholder:text-muted-foreground/60 h-8 min-w-0 flex-1 rounded-lg border bg-transparent px-2.5 text-xs outline-none focus-visible:ring-1 focus-visible:ring-foreground/30"
              />
              <button
                type="button"
                disabled={isCompleting || !customText.trim()}
                onClick={submitCustom}
                className="bg-foreground text-background h-8 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-40"
              >
                {finalStep ? completeLabel : "下一步"}
              </button>
            </div>
          ) : (
            <button
              type="button"
              disabled={isCompleting}
              onClick={() => setCustomOpen(true)}
              className="text-muted-foreground hover:text-foreground w-full rounded-lg px-2 py-1.5 text-left text-xs transition-colors hover:bg-foreground/[0.04]"
            >
              其他，我想自己输入…
            </button>
          )}
        </div>
      ) : null}
    </div>
  );
}
