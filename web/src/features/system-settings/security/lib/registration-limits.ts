/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { z } from 'zod'

const validationMessage = 'Enter an integer from 1 to 100000'
const limit = z
  .number({ error: validationMessage })
  .refine(
    (value) => Number.isInteger(value) && value >= 1 && value <= 100000,
    validationMessage
  )

export const registrationLimitsSchema = z.object({
  ip_short: limit,
  ip_day: limit,
  network_day: limit,
  site_minute: limit,
  email_hour: limit,
  created_ip: limit,
  created_browser: limit,
  created_site: limit,
})

export type RegistrationLimits = z.infer<typeof registrationLimitsSchema>
