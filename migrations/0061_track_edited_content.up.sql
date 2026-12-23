create table if not exists posts_comments_edited (
	id bigint unsigned not null auto_increment,
	target_id binary (12) not null,
	target_type tinyint not null,
	edited_at datetime,

	primary key (id),
    unique index (target_id, target_type)
);

CREATE INDEX idx_edited_at ON posts_comments_edited(edited_at);

insert into posts_comments_edited (target_id, target_type, edited_at)
    select id, 0, edited_at
    from posts
    where edited_at is not null and not deleted;

insert into posts_comments_edited (target_id, target_type, edited_at)
    select id, 1, edited_at
    from comments
    where edited_at is not null and deleted_at is null;