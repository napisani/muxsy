import styles from "./Screen.module.css";

export function JumpToLatest({ onJump }: { onJump: () => void }) {
  return (
    <button type="button" className={styles.jumpLatest} onClick={onJump}>
      Jump to latest
    </button>
  );
}
