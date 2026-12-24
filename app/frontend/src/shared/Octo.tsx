export function Octo({ size }: { size: number }) {
  return (
    <svg className="octo" aria-hidden="true" width={size} height={size} viewBox="60 76 392 372">
      <path className="octo-arms" d="M190 268C150 330 84 318 84 262C84 236 92 222 92 204M322 268C362 330 428 318 428 262C428 236 420 222 420 204M206 290C196 372 150 392 112 372M306 290C316 372 362 392 400 372M236 296C238 360 226 398 196 424M276 296C274 360 286 398 316 424" />
      <path className="octo-head" d="M256 92C334 92 370 146 370 206C370 262 338 316 256 316C174 316 142 262 142 206C142 146 178 92 256 92Z" />
      <circle className="octo-eye" cx="214" cy="220" r="26" />
      <circle className="octo-eye" cx="298" cy="220" r="26" />
    </svg>
  );
}
