-- Business table for the example and Seata's client-side undo log, which the
-- seata-at-mysql driver writes a row to per branch and deletes on commit.
CREATE TABLE IF NOT EXISTS account (
  id      BIGINT PRIMARY KEY AUTO_INCREMENT,
  name    VARCHAR(64) NOT NULL UNIQUE,
  balance BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- From Seata's official mysql.sql (client side).
CREATE TABLE IF NOT EXISTS undo_log (
  branch_id     BIGINT       NOT NULL,
  xid           VARCHAR(128) NOT NULL,
  context       VARCHAR(128) NOT NULL,
  rollback_info LONGBLOB     NOT NULL,
  log_status    INT(11)      NOT NULL,
  log_created   DATETIME(6)  NOT NULL,
  log_modified  DATETIME(6)  NOT NULL,
  ext           VARCHAR(100) DEFAULT NULL,
  PRIMARY KEY (branch_id),
  KEY idx_xid (xid)
) ENGINE=InnoDB AUTO_INCREMENT=1 DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;
