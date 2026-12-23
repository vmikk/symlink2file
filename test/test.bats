
## Load Bats helpers; run each test in its own temporary directory
setup() {
    load 'test_helper/bats-support/load'
    load 'test_helper/bats-assert/load'
    load 'test_helper/bats-file/load'

    ## Binary under test (override with SYMLINK2FILE_BIN)
    BIN="${SYMLINK2FILE_BIN:-$BATS_TEST_DIRNAME/../symlink2file}"
    cd "$BATS_TEST_TMPDIR"
}

skip_if_root() {
    if [[ $(id -u) -eq 0 ]]; then
        skip "permission checks do not apply to root"
    fi
}

## No temporary files of symlink2file left anywhere below the given directory
assert_no_leftovers() {
    run find "$1" -name '.symlink2file-tmp-*'
    assert_output ""
}

@test "can run symlink2file" {
    "$BIN" -h
}

@test "symlinking workflow ok" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"

    ## Check if links are correctly created
    assert_symlink_to test_files/111.txt test_symlinks/111.txt
}


@test "broken links, keep" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"
    ln -s "$(pwd)/test_files/222.txt" "./test_symlinks/222.txt"

    ## MD5 of original file
    original_md5=$(md5sum ./test_files/111.txt | awk '{ print $1 }')

    ## Replace symlinks
    run "$BIN" --broken-symlinks keep ./test_symlinks
    assert_success

    ## Original and symlinked files are OK
    assert_exist ./test_files/111.txt
    assert_exist ./test_symlinks/111.txt

    ## Broken link kept
    assert_link_exists ./test_symlinks/222.txt
    assert_file_not_exists ./test_symlinks/222.txt

    ## Backup in place
    assert_link_exists ./test_symlinks/.symlink2file/111.txt

    ## No broken backup
    assert_link_not_exists ./test_symlinks/.symlink2file/222.txt

    ## MD5 of replaced symlink
    replaced_md5=$(md5sum ./test_symlinks/111.txt | awk '{ print $1 }')

    ## Validate MD5
    assert_equal $original_md5 $replaced_md5
}

@test "broken links, delete" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"
    ln -s "$(pwd)/test_files/222.txt" "./test_symlinks/222.txt"

    run "$BIN" --broken-symlinks delete ./test_symlinks
    assert_success

    ## Original and symlinked files are OK
    assert_exist ./test_files/111.txt
    assert_exist ./test_symlinks/111.txt

    ## Broken link removed
    assert_link_not_exists ./test_symlinks/222.txt
    assert_file_not_exists ./test_symlinks/222.txt

    ## Backups in place
    assert_link_exists ./test_symlinks/.symlink2file/111.txt
    assert_link_exists ./test_symlinks/.symlink2file/222.txt
}


@test "backup enabled" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"

    ## No backup dir prior the run, symlink present
    assert_dir_not_exists ./test_symlinks/.symlink2file/
    assert_link_exists ./test_symlinks/111.txt

    run "$BIN" ./test_symlinks
    assert_success

    ## Backup dir created, symlink inside
    assert_dir_exists ./test_symlinks/.symlink2file/
    assert_link_exists ./test_symlinks/.symlink2file/111.txt

    ## Link was replaced with original file
    assert_link_not_exists ./test_symlinks/111.txt
    assert_file_exists ./test_symlinks/111.txt
}


@test "backup disabled" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"

    ## No backup dir prior the run, symlink present
    assert_dir_not_exists ./test_symlinks/.symlink2file/
    assert_link_exists ./test_symlinks/111.txt

    run "$BIN" --no-backup ./test_symlinks
    assert_success

    ## Backup dir is missing
    assert_dir_not_exists ./test_symlinks/.symlink2file/

    ## Link was replaced with original file
    assert_link_not_exists ./test_symlinks/111.txt
    assert_file_exists ./test_symlinks/111.txt
}

@test "multiple files, md5" {
    mkdir -p ./test_files ./test_symlinks/

    ## Generate 10 random files of 100kB each
    for i in {1..10}; do
        dd if=/dev/urandom of="./test_files/file_${i}.txt" bs=100 count=1024 2>/dev/null
    done

    ## Create symlinks
    for file in $(pwd)/test_files/*; do
        ln -s "$file" ./test_symlinks/$(basename "$file")
    done

    ## Replace symlinks
    run "$BIN" ./test_symlinks
    assert_success

    ## Compare MD5 checksums of original files and replaced symlinks
    for file in ./test_files/*; do

        filename=$(basename "$file")

        ## Calculate MD5 checksums
        original_md5=$(md5sum "$file" | awk '{print $1}')
        replaced_md5=$(md5sum ./test_symlinks/"${filename}" | awk '{print $1}')

        ## Validate MD5s
        assert_equal $original_md5 $replaced_md5
    done
}

@test "chained symlinks resolve correctly" {
    mkdir -p ./test_files ./test_symlinks/

    # Create original file
    echo "test content for symlink2file" > test_files/original.txt

    # Create chain of symlinks
    ln -s "$(pwd)/test_files/original.txt" "./test_files/link1.txt"
    ln -s "$(pwd)/test_files/link1.txt" "./test_files/link2.txt"
    ln -s "$(pwd)/test_files/link2.txt" "./test_symlinks/final.txt"

    # Verify initial state
    assert_file_exists ./test_files/original.txt
    assert_symlink_to test_files/original.txt test_files/link1.txt
    assert_symlink_to test_files/link1.txt test_files/link2.txt
    assert_symlink_to test_files/link2.txt test_symlinks/final.txt

    # Replace symlink
    run "$BIN" ./test_symlinks
    assert_success

    # Verify the final symlink was replaced with a regular file
    assert_file_exists     ./test_symlinks/final.txt
    assert_link_not_exists ./test_symlinks/final.txt

    # Verify content matches
    original_md5=$(md5sum ./test_files/original.txt | awk '{ print $1 }')
    final_md5=$(md5sum ./test_symlinks/final.txt | awk '{ print $1 }')
    assert_equal $original_md5 $final_md5

    # Verify backup was created
    assert_link_exists ./test_symlinks/.symlink2file/final.txt
}

@test "directory symlinks are materialized and nested symlinks are replaced" {
    mkdir -p ./test_files/source_dir/subdir ./test_symlinks/

    echo "root file" > ./test_files/source_dir/root.txt
    echo "nested file" > ./test_files/source_dir/subdir/nested.txt
    echo "linked content" > ./test_files/shared.txt

    ln -s "$(pwd)/test_files/shared.txt" "./test_files/source_dir/linked.txt"
    ln -s "$(pwd)/test_files/source_dir" "./test_symlinks/dirlink"

    run "$BIN" ./test_symlinks
    assert_success

    assert_dir_exists ./test_symlinks/dirlink
    assert_link_not_exists ./test_symlinks/dirlink
    assert_link_exists ./test_symlinks/.symlink2file/dirlink

    assert_file_exists ./test_symlinks/dirlink/root.txt
    assert_file_exists ./test_symlinks/dirlink/subdir/nested.txt
    assert_file_exists ./test_symlinks/dirlink/linked.txt
    assert_link_not_exists ./test_symlinks/dirlink/linked.txt

    original_root_md5=$(md5sum ./test_files/source_dir/root.txt | awk '{ print $1 }')
    copied_root_md5=$(md5sum ./test_symlinks/dirlink/root.txt | awk '{ print $1 }')
    assert_equal $original_root_md5 $copied_root_md5

    original_nested_md5=$(md5sum ./test_files/source_dir/subdir/nested.txt | awk '{ print $1 }')
    copied_nested_md5=$(md5sum ./test_symlinks/dirlink/subdir/nested.txt | awk '{ print $1 }')
    assert_equal $original_nested_md5 $copied_nested_md5

    original_linked_md5=$(md5sum ./test_files/shared.txt | awk '{ print $1 }')
    copied_linked_md5=$(md5sum ./test_symlinks/dirlink/linked.txt | awk '{ print $1 }')
    assert_equal $original_linked_md5 $copied_linked_md5

    assert_dir_exists ./test_files/source_dir
    assert_link_exists ./test_files/source_dir/linked.txt

    ## No nested backups inside the copied directory
    assert_dir_not_exists ./test_symlinks/dirlink/.symlink2file
}

@test "--no-recurse leaves subdirectories alone" {
    mkdir -p d/sub
    echo a > a.txt
    ln -s "$(pwd)/a.txt" d/top.txt
    ln -s "$(pwd)/a.txt" d/sub/nested.txt

    run "$BIN" --no-recurse d
    assert_success

    assert_link_not_exists d/top.txt
    assert_file_exists d/top.txt
    assert_link_exists d/sub/nested.txt
}

@test "file permissions and modification time are preserved" {
    echo a > a.txt
    chmod 640 a.txt
    touch -d '2020-01-02 03:04:05' a.txt
    mkdir d
    ln -s "$(pwd)/a.txt" d/a.txt

    run "$BIN" d
    assert_success

    assert_link_not_exists d/a.txt
    assert_equal "$(stat -c '%a %Y' d/a.txt)" "$(stat -c '%a %Y' a.txt)"
}

@test "names with spaces" {
    mkdir -p "d d"
    echo a > "a file.txt"
    ln -s "$(pwd)/a file.txt" "d d/a link.txt"

    run "$BIN" "d d"
    assert_success

    assert_link_not_exists "d d/a link.txt"
    assert_file_exists "d d/a link.txt"
    assert_link_exists "d d/.symlink2file/a link.txt"
}

@test "root argument that is a symlink: its directory is processed, the root symlink is kept" {
    mkdir -p real
    echo a > a.txt
    ln -s "$(pwd)/a.txt" real/a.txt
    ln -s real rootlink

    run "$BIN" rootlink
    assert_success

    ## The root symlink is not replaced with a copy of the whole directory
    assert_link_exists rootlink
    assert_dir_not_exists .symlink2file

    ## Symlinks inside it are processed
    assert_link_not_exists real/a.txt
    assert_file_exists real/a.txt
}

@test "unsupported target type is skipped, other symlinks are still processed" {
    mkdir d
    echo a > a.txt
    ln -s /dev/null d/a_null
    ln -s "$(pwd)/a.txt" d/b.txt

    run "$BIN" d
    assert_failure 1
    assert_output --partial "Skipping"
    refute_output --partial "Usage:"

    assert_link_exists d/a_null
    assert_link_not_exists d/b.txt
    assert_file_exists d/b.txt
    assert_no_leftovers d
}

@test "inaccessible target is not treated as broken and is never deleted" {
    skip_if_root
    mkdir -p locked d
    echo secret > locked/f.txt
    ln -s "$(pwd)/locked/f.txt" d/f.txt
    chmod 000 locked

    run "$BIN" --broken-symlinks delete --no-backup d
    chmod 755 locked

    assert_failure 1
    assert_output --partial "cannot access symlink target"
    assert_link_exists d/f.txt
}

@test "unreadable target file: the symlink is kept" {
    skip_if_root
    mkdir d
    echo secret > f.txt
    chmod 000 f.txt
    ln -s "$(pwd)/f.txt" d/f.txt

    run "$BIN" d
    chmod 644 f.txt

    assert_failure 1
    assert_link_exists d/f.txt
    assert_dir_not_exists d/.symlink2file
    assert_no_leftovers d
}

@test "unreadable subdirectory does not stop the run" {
    skip_if_root
    mkdir -p d/a d/locked d/z
    echo a > a.txt
    ln -s "$(pwd)/a.txt" d/a/l1
    ln -s "$(pwd)/a.txt" d/z/l2
    chmod 000 d/locked

    run "$BIN" d
    chmod 755 d/locked

    assert_failure 1
    assert_output --partial "cannot read directory"
    assert_link_not_exists d/a/l1
    assert_link_not_exists d/z/l2
}

@test "symlink to a read-only directory is copied with its permissions" {
    mkdir -p ref/sub d
    echo a > ref/a.txt
    echo b > ref/sub/b.txt
    chmod 555 ref/sub ref
    ln -s "$(pwd)/ref" d/ref

    run "$BIN" d
    modes="$(stat -c '%a' d/ref d/ref/sub | tr '\n' ' ')"
    chmod -R u+w ref d

    assert_success
    assert_link_not_exists d/ref
    assert_equal "$modes" "555 555 "
    assert_equal "$(cat d/ref/sub/b.txt)" "b"
}

@test "re-run resumes when an identical backup already exists" {
    mkdir -p d/.symlink2file
    echo a > a.txt
    ln -s "$(pwd)/a.txt" d/a.txt
    ## Backup left by an interrupted run
    ln -s "$(pwd)/a.txt" d/.symlink2file/a.txt

    run "$BIN" d
    assert_success

    assert_link_not_exists d/a.txt
    assert_file_exists d/a.txt
    assert_link_exists d/.symlink2file/a.txt
    assert_link_not_exists "d/.symlink2file/a.txt.~1~"
}

@test "backup with the same name but another target gets a numbered name" {
    mkdir -p d/.symlink2file
    echo a > a.txt
    echo b > b.txt
    ln -s "$(pwd)/b.txt" d/x.txt
    ln -s "$(pwd)/a.txt" d/.symlink2file/x.txt

    run "$BIN" d
    assert_success

    assert_symlink_to a.txt d/.symlink2file/x.txt
    assert_symlink_to b.txt "d/.symlink2file/x.txt.~1~"
}

@test "relative symlinks inside a symlinked directory resolve from their original location" {
    mkdir -p data/genome data/fasta proj/fasta
    echo REAL > data/fasta/chr1.fa
    ln -s ../fasta/chr1.fa data/genome/chr1.fa
    ## A different file at the place the relative symlink would point to from the copy
    echo WRONG > proj/fasta/chr1.fa
    ln -s "$(pwd)/data/genome" proj/genome

    run "$BIN" proj
    assert_success

    assert_link_not_exists proj/genome
    assert_link_not_exists proj/genome/chr1.fa
    assert_equal "$(cat proj/genome/chr1.fa)" "REAL"

    ## The source directory is untouched
    assert_link_exists data/genome/chr1.fa
}

@test "names containing '.symlink2file' do not hide other entries" {
    mkdir d
    echo a > a.txt
    touch d/0.symlink2file.txt
    ln -s "$(pwd)/a.txt" d/a.txt

    run "$BIN" d
    assert_success
    assert_link_not_exists d/a.txt
    assert_file_exists d/a.txt
}

@test "root path containing '.symlink2file' is processed" {
    mkdir my.symlink2file.run
    echo a > a.txt
    ln -s "$(pwd)/a.txt" my.symlink2file.run/a.txt

    run "$BIN" my.symlink2file.run
    assert_success
    assert_link_not_exists my.symlink2file.run/a.txt
}

@test "symlink to its own ancestor directory is skipped" {
    mkdir -p d/sub
    echo a > d/a.txt
    ln -s .. d/sub/up

    run "$BIN" d
    assert_failure 1
    assert_output --partial "Skipping"

    assert_link_exists d/sub/up
    assert_no_leftovers d
}

@test "cycles inside a symlinked directory are cut" {
    mkdir -p src/inner d
    echo a > src/a.txt
    ln -s .. src/inner/loop
    ln -s "$(pwd)/src" d/copy

    run "$BIN" d
    assert_failure 1
    assert_output --partial "Skipping"

    assert_link_not_exists d/copy
    assert_file_exists d/copy/a.txt
    ## The cyclic symlink is kept, pointing to the original directory
    assert_symlink_to src d/copy/inner/loop
    assert_no_leftovers d
}

@test "broken symlinks inside a symlinked directory follow --broken-symlinks" {
    mkdir -p src d1 d2
    echo a > src/a.txt
    ln -s missing.txt src/broken
    ln -s "$(pwd)/src" d1/copy
    ln -s "$(pwd)/src" d2/copy

    run "$BIN" d1
    assert_success
    ## Kept, with an absolute target, so it does not point somewhere else from its new location
    assert_link_exists d1/copy/broken
    assert_equal "$(readlink d1/copy/broken)" "$(pwd -P)/src/missing.txt"

    run "$BIN" --broken-symlinks delete d2
    assert_success
    assert_link_not_exists d2/copy/broken
}

@test "leftovers of an interrupted run are reported and not processed" {
    mkdir d
    echo a > a.txt
    ln -s "$(pwd)/a.txt" d/.symlink2file-tmp-old-0123
    echo partial > d/.symlink2file-tmp-4567

    run "$BIN" d
    assert_success
    assert_output --partial "leftover"
    assert_link_exists d/.symlink2file-tmp-old-0123
}

@test "second run changes nothing" {
    mkdir -p d/sub src
    echo a > a.txt
    echo b > src/b.txt
    ln -s "$(pwd)/a.txt" d/a.txt
    ln -s "$(pwd)/a.txt" d/sub/a.txt
    ln -s "$(pwd)/src" d/dir
    ln -s /nonexistent d/broken

    run "$BIN" d
    assert_success
    before="$(find d -printf '%p %y %s %m %T@\n' | sort)"

    run "$BIN" d
    assert_success
    assert_output --partial "replaced 0 files, 0 directories"
    after="$(find d -printf '%p %y %s %m %T@\n' | sort)"

    assert_equal "$before" "$after"
}

@test "--no-fsync replaces file and directory symlinks" {
    mkdir -p d src
    echo a > a.txt
    echo b > src/b.txt
    ln -s "$(pwd)/a.txt" d/a.txt
    ln -s "$(pwd)/src" d/dir

    run "$BIN" --no-fsync d
    assert_success

    assert_link_not_exists d/a.txt
    assert_link_not_exists d/dir
    assert_equal "$(cat d/a.txt)" "a"
    assert_equal "$(cat d/dir/b.txt)" "b"
    assert_link_exists d/.symlink2file/a.txt
    assert_no_leftovers d
}

@test "--no-fsync skips fsync calls" {
    command -v strace >/dev/null || skip "strace is not installed"
    strace -o /dev/null true 2>/dev/null || skip "tracing is not permitted"

    ## One symlink to a file and one to a directory containing a file: two copied files
    make_tree() {
        rm -rf d src
        mkdir -p d src
        echo a > a.txt
        echo b > src/b.txt
        ln -s "$(pwd)/a.txt" d/a.txt
        ln -s "$(pwd)/src" d/dir
    }

    make_tree
    run strace -f -e trace=fsync -o trace.log "$BIN" d
    assert_success
    assert_equal "$(grep -c 'fsync(' trace.log)" "2"

    make_tree
    run strace -f -e trace=fsync -o trace.log "$BIN" --no-fsync d
    assert_success
    assert_equal "$(grep -c 'fsync(' trace.log)" "0"
}
