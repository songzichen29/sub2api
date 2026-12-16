CREATE TABLE IF NOT EXISTS user_tags (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(64) NOT NULL UNIQUE,
    color CHAR(7) NOT NULL
) CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS user_tag_members (
    tag_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL,
    PRIMARY KEY(tag_id,user_id),
    FOREIGN KEY(tag_id) REFERENCES user_tags(id) ON DELETE CASCADE,
    FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS user_tag_group_rates (
    tag_id BIGINT NOT NULL,
    group_id BIGINT NOT NULL,
    rate_multiplier DECIMAL(10,4) NOT NULL CHECK (rate_multiplier > 0),
    PRIMARY KEY(tag_id,group_id),
    FOREIGN KEY(tag_id) REFERENCES user_tags(id) ON DELETE CASCADE,
    FOREIGN KEY(group_id) REFERENCES `groups`(id) ON DELETE CASCADE
);
