import { CircleAlert } from "lucide-react"

import {
  Alert,
  AlertDescription,
  AlertTitle,
} from "@/components/atoms/ui/alert"

export function FormError({ message }: { message: string }) {
  if (!message) {
    return null
  }
  return (
    <Alert variant="destructive">
      <CircleAlert />
      <AlertTitle>Action not completed</AlertTitle>
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  )
}
