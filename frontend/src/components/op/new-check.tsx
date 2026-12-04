"use client";

import { Fragment } from "react";
import { useSearchParams } from "next/navigation";
import { getTask } from "@/lib/task-queue";
import { CheckWatch, ProductStep } from "./screens/product-step";

// Step 1, or a check from the task queue as it runs (?task=…). A new ?fresh=
// remounts the form: "Run in background" opens a new, empty one at the same
// address (lib/task-queue).
export function NewCheck() {
  const params = useSearchParams();
  const task = params.get("task");
  if (task && getTask(task)) return <CheckWatch key={task} id={task} />;
  return (
    <Fragment key={params.get("fresh") ?? ""}>
      <ProductStep />
    </Fragment>
  );
}
