variable "image_tag" {
  description = "The commit to run: CI tags each image with its full SHA. An older one rolls back."
  type        = string

  validation {
    condition     = can(regex("^[0-9a-f]{40}$", var.image_tag))
    error_message = "Give the full 40-character commit SHA. A tag that can move would make a rollback a guess."
  }
}

variable "region" {
  type    = string
  default = "ap-southeast-1"
}

variable "replicas" {
  description = "How many tasks run: at least min, up to max when they are busy. Two is the least that survives losing a zone."
  type        = object({ min = number, max = number })
  default     = { min = 2, max = 4 }

  validation {
    condition     = var.replicas.min >= 2 && var.replicas.max >= var.replicas.min
    error_message = "Run at least two replicas, and max no lower than min."
  }
}

variable "allowed_origins" {
  description = "Sites whose pages may call the API."
  type        = list(string)
  default     = ["https://katanaid.com", "https://www.katanaid.com"]
}
