/** ApiError preserves transport or explicit protocol rejection classification. */
export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}
